package engine

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"melechetai/internal/llm"
	"melechetai/internal/store"
)

// Every model call is made with one person's own API key. The platform has no
// key of its own: the providers' terms require each person to use their own,
// and to be the one who pays.
//
// A ticket, a brief and a schedule each have one payer (store.Payer): the
// person who started it when they have a usable key, otherwise the project's
// owner. Agent runs and the orchestrator's own calls use that person's key
// and nobody else's. Which provider's key that is follows from the model
// (models.go).

// ErrKey is returned when work cannot start or continue for want of a usable
// API key. Its text is written for the person reading it.
type ErrKey struct{ msg string }

func (e ErrKey) Error() string { return e.msg }

type actorKey struct{}
type payerKey struct{}

// WithActor marks ctx as acting for a signed-in person. What they start is
// paid with their key when they have one.
func WithActor(ctx context.Context, userID string) context.Context {
	return context.WithValue(ctx, actorKey{}, userID)
}

func actorOf(ctx context.Context) string {
	id, _ := ctx.Value(actorKey{}).(string)
	return id
}

// withPayer marks ctx with the person whose key pays for model calls made
// with it.
func withPayer(ctx context.Context, userID string) context.Context {
	return context.WithValue(ctx, payerKey{}, userID)
}

func payerOf(ctx context.Context) string {
	id, _ := ctx.Value(payerKey{}).(string)
	return id
}

// keyRing hands out decrypted keys, remembering each for a short time so a
// run's many requests do not each decrypt and audit.
type keyRing struct {
	pii   *store.PII
	mu    sync.Mutex
	cache map[keyOf]cachedKey
	// changes counts how often a key was forgotten. A read that began before
	// a change must not put the old key back.
	changes map[keyOf]int
}

// keyOf names one key: a person's for a provider.
type keyOf struct{ user, provider string }

type cachedKey struct {
	key   string
	until time.Time
}

const keyCacheFor = 5 * time.Minute

// secret returns a person's key when they have one that the provider
// accepts.
func (k *keyRing) secret(ctx context.Context, userID, provider string) (string, error) {
	if userID == "" {
		return "", store.ErrNotFound
	}
	of := keyOf{userID, provider}
	k.mu.Lock()
	c, ok := k.cache[of]
	seen := k.changes[of]
	k.mu.Unlock()
	if ok && time.Now().Before(c.until) {
		return c.key, nil
	}
	info, err := k.pii.APIKeyInfo(ctx, userID, provider)
	if err != nil {
		return "", err
	}
	if info.Status != string(llm.Valid) {
		return "", fmt.Errorf("the key is %s", info.Status)
	}
	key, err := k.pii.APIKeySecret(ctx, "engine", userID, provider)
	if err != nil {
		return "", err
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.changes[of] != seen {
		return "", errors.New("the key changed just now")
	}
	k.cache[of] = cachedKey{key, time.Now().Add(keyCacheFor)}
	return key, nil
}

func (k *keyRing) forget(userID, provider string) {
	of := keyOf{userID, provider}
	k.mu.Lock()
	delete(k.cache, of)
	k.changes[of]++
	k.mu.Unlock()
}

// forgetKeys drops everything remembered about a person's keys.
func (e *Engine) forgetKeys(userID string) {
	for _, p := range e.cfg.Providers {
		e.keys.forget(userID, p.ID())
		e.offers.Delete(keyOf{userID, p.ID()})
	}
}

// nameOf is how a person is named in a sentence about their key. Names are
// remembered for a while: the sentence is rebuilt on every scheduler tick
// while work is paused, and each profile read is audited.
func (e *Engine) nameOf(ctx context.Context, userID string) string {
	if v, ok := e.names.Load(userID); ok {
		if c := v.(cachedKey); time.Now().Before(c.until) {
			return c.key
		}
	}
	name := "The project's owner"
	if p, err := e.pii.Profile(ctx, "engine:key", userID); err != nil {
		return name // not remembered: the next read may succeed
	} else if p.Name != "" {
		name = p.Name
	} else if p.Email != "" {
		name = p.Email
	}
	e.names.Store(userID, cachedKey{name, time.Now().Add(time.Hour)})
	return name
}

// isKeyReason reports whether a ticket's pause reason is about an API key or
// an account (payTrouble wrote it) and not about the budget.
func isKeyReason(reason string) bool {
	return strings.Contains(reason, "API key") || strings.Contains(reason, "out of credit") || strings.Contains(reason, "suspended")
}

// payTrouble says why work in a project cannot be paid for right now: the
// payer's key (keyTrouble), or the project's owner being suspended, in which
// case nothing runs there whoever would pay. Empty when work may run.
func (e *Engine) payTrouble(ctx context.Context, payer, projectID string) string {
	if p, err := e.st.Q().Project(ctx, projectID); err == nil && p.OwnerUserID != payer {
		if u, err := e.st.Q().User(ctx, p.OwnerUserID); err == nil && u.Status != "active" {
			return "The account of this project's owner is suspended, so work here is paused."
		}
	}
	return e.keyTrouble(ctx, payer)
}

// usableKey returns a person's key for a call about to be made. The account
// is looked at every time, not only when work is scheduled: a suspended
// account's key is not used again, also by a run already under way.
func (e *Engine) usableKey(ctx context.Context, userID, provider string) (string, error) {
	if u, err := e.st.Q().User(ctx, userID); err != nil || u.Status != "active" {
		return "", errors.New("the account is not active")
	}
	return e.keys.secret(ctx, userID, provider)
}

// keyTrouble says why a person cannot pay for work right now, in words for
// the people of the project. It is empty when the key that pays for their
// default models is usable.
func (e *Engine) keyTrouble(ctx context.Context, userID string) string {
	return e.keyTroubleWith(ctx, userID, e.providerOf(ctx, userID))
}

// keyTroubleWith is keyTrouble about the key for one provider.
func (e *Engine) keyTroubleWith(ctx context.Context, userID string, p llm.Provider) string {
	// A suspended account pays for nothing.
	if u, err := e.st.Q().User(ctx, userID); err == nil && u.Status != "active" {
		return "The account of " + e.nameOf(ctx, userID) + " is suspended, so work on its API key is paused."
	}
	keys, err := e.pii.APIKeys(ctx, userID)
	if err != nil {
		// Not knowing is not trouble: pausing or failing work over one failed
		// read would outlast the failure. The call itself fails if the key
		// really cannot be used.
		slog.Warn("could not read an API key's standing", "user", userID, "err", err)
		return ""
	}
	info, ok := keys[p.ID()]
	switch {
	case len(keys) == 0:
		return e.nameOf(ctx, userID) + " has no API key saved, so no agent can work. They add one under Settings."
	case !ok:
		return e.nameOf(ctx, userID) + " has no " + p.Name() + " API key saved. They add one under Settings."
	case info.Status == string(llm.Invalid):
		return p.Name() + " refused the API key of " + e.nameOf(ctx, userID) + ". They replace it under Settings; work then continues."
	case info.Status == string(llm.OutOfCredit):
		return "The " + p.Name() + " account of " + e.nameOf(ctx, userID) + " is out of credit. After adding credit they press \"Check again\" under Settings; work then continues."
	}
	return ""
}

// PayerFor decides whose key pays for something the acting person starts in
// a project: their own when it is usable, otherwise the project owner's. It
// is ErrKey when neither has a usable key.
func (e *Engine) PayerFor(ctx context.Context, projectID string) (string, error) {
	p, err := e.st.Q().Project(ctx, projectID)
	if err != nil {
		return "", err
	}
	actor := actorOf(ctx)
	if actor != "" && e.keyTrouble(ctx, actor) == "" {
		return actor, nil
	}
	why := e.keyTrouble(ctx, p.OwnerUserID)
	if why == "" {
		return p.OwnerUserID, nil
	}
	if actor == "" || actor == p.OwnerUserID {
		return "", ErrKey{why}
	}
	return "", ErrKey{"You have no usable API key, and neither has this project's owner. Add yours under Settings. (" + why + ")"}
}

// assignPayer records the payer of a new ticket, brief or schedule.
func (e *Engine) assignPayer(ctx context.Context, kind, id, projectID string) error {
	payer, err := e.PayerFor(ctx, projectID)
	if err != nil {
		return err
	}
	return e.st.Q().SetPayer(ctx, kind, id, payer)
}

// CreateTicket stores a ticket the acting person starts, together with whose
// key pays for it. It is ErrKey, and nothing is stored, when nobody's can.
func (e *Engine) CreateTicket(ctx context.Context, n store.NewTicket) (store.Ticket, error) {
	payer, err := e.PayerFor(ctx, n.ProjectID)
	if err != nil {
		return store.Ticket{}, err
	}
	var t store.Ticket
	err = e.st.Tx(ctx, func(q store.Q) error {
		var err error
		if t, err = q.CreateTicketWith(ctx, n); err != nil {
			return err
		}
		return q.SetPayer(ctx, "ticket", t.ID, payer)
	})
	return t, err
}

// paying returns ctx marked with the payer of a ticket, brief or schedule,
// so model calls made with it use that person's key.
func (e *Engine) paying(ctx context.Context, kind, id string) context.Context {
	payer, err := e.st.Q().Payer(ctx, kind, id)
	if err != nil {
		return ctx
	}
	return withPayer(ctx, payer)
}

// payingFor marks ctx with who pays for an answer. When a person asked, in
// chat or on a ticket, it is paid like anything else they start: naming
// someone else's ticket in a message does not move the cost to that
// ticket's payer. With nobody asking (a report the workflow writes about a
// ticket), the ticket's payer pays.
func (e *Engine) payingFor(ctx context.Context, projectID, ticketID string) (context.Context, error) {
	if ticketID != "" && actorOf(ctx) == "" {
		return e.paying(ctx, "ticket", ticketID), nil
	}
	payer, err := e.PayerFor(ctx, projectID)
	if err != nil {
		return ctx, err
	}
	return withPayer(ctx, payer), nil
}

// NotifyUser tells one person something that is theirs alone.
func (e *Engine) NotifyUser(ctx context.Context, userID, url, kind, title, body string) {
	e.notify.NotifyUser(ctx, userID, url, kind, title, body)
}

// provider finds a provider by its id.
func (e *Engine) provider(id string) (llm.Provider, error) {
	for _, p := range e.cfg.Providers {
		if p.ID() == id {
			return p, nil
		}
	}
	return nil, invalid("There is no provider %q", id)
}

// Providers are the companies whose models can be used here.
func (e *Engine) Providers() []llm.Provider { return e.cfg.Providers }

// Keys are a person's keys by provider, and whose models their defaults are.
func (e *Engine) Keys(ctx context.Context, userID string) (map[string]store.APIKey, string, error) {
	keys, err := e.pii.APIKeys(ctx, userID)
	return keys, e.providerOf(ctx, userID).ID(), err
}

// checkKey asks the provider whether it accepts a key.
func (e *Engine) checkKey(ctx context.Context, p llm.Provider, key string) error {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	_, err := p.Models(ctx, key)
	return keyProblem(p, err)
}

// keyProblem is the answer to a person whose key was just tried.
func keyProblem(p llm.Provider, err error) error {
	var api *llm.APIError
	switch {
	case err == nil:
		return nil
	case errors.As(err, &api) && api.Standing == llm.OutOfCredit:
		return invalid("%s says this account has no credit. Add credit there, then check again.", p.Name())
	case errors.As(err, &api) && api.Refused():
		return invalid("%s did not accept this key. Check that you copied all of it, that it has not been deleted, and that it may be used for models.", p.Name())
	}
	slog.Warn("could not check an API key", "provider", p.ID(), "err", err)
	return invalid("%s could not be reached to check the key. Try again in a moment.", p.Name())
}

// SaveKey checks a person's key with its provider and stores it.
func (e *Engine) SaveKey(ctx context.Context, userID, provider, key string) error {
	p, err := e.provider(provider)
	if err != nil {
		return err
	}
	key = strings.TrimSpace(key)
	if err := p.CheckFormat(key); err != nil {
		return invalid("%s", err)
	}
	if err := e.checkKey(ctx, p, key); err != nil {
		return err
	}
	// Settled before the key counts, so that a second key never moves the
	// defaults, and the bill, to another company by itself.
	if err := e.settleProvider(ctx, userID, p); err != nil {
		return err
	}
	if err := e.pii.SaveAPIKey(ctx, "api:key", userID, provider, key); err != nil {
		return err
	}
	e.keyChanged(userID, provider)
	return nil
}

// settleProvider records whose models a person's defaults are when they save
// a key: the provider they already use, or that of their first key.
func (e *Engine) settleProvider(ctx context.Context, userID string, first llm.Provider) error {
	u, err := e.st.Q().User(ctx, userID)
	if err != nil || u.ModelProvider != "" {
		return err
	}
	keys, err := e.pii.APIKeys(ctx, userID)
	if err != nil {
		return err
	}
	if len(keys) > 0 {
		first = e.providerOf(ctx, userID)
	}
	return e.st.Q().SetModelProvider(ctx, userID, first.ID())
}

func (e *Engine) keyChanged(userID, provider string) {
	e.keys.forget(userID, provider)
	e.offers.Delete(keyOf{userID, provider}) // another key may be offered other models
	e.Kick()                                 // work that waited for this key continues, or pauses
}

// RecheckKey is for a key that was refused or out of credit: when the
// provider accepts it again it counts as usable, and work that waited
// continues.
func (e *Engine) RecheckKey(ctx context.Context, userID, provider string) error {
	p, err := e.provider(provider)
	if err != nil {
		return err
	}
	key, err := e.pii.APIKeySecret(ctx, "api:key", userID, provider)
	if err != nil {
		return err
	}
	if err := e.checkKey(ctx, p, key); err != nil {
		return err
	}
	// Listing models works without credit. For a key that ran out, one very
	// short message (a small fraction of a cent) is the only way to know
	// whether there is credit again.
	if info, err := e.pii.APIKeyInfo(ctx, userID, provider); err == nil && info.Status == string(llm.OutOfCredit) {
		if err := keyProblem(p, p.Probe(ctx, key, e.tierModel(ctx, userID, p, cheapTier))); err != nil {
			return err
		}
	}
	if _, err := e.pii.SetAPIKeyStatus(ctx, userID, provider, string(llm.Valid), ""); err != nil {
		return err
	}
	e.keyChanged(userID, provider)
	return nil
}

// DeleteKey removes a key. When it paid for the person's default models, and
// they have another, the defaults move to that one.
func (e *Engine) DeleteKey(ctx context.Context, userID, provider string) error {
	if _, err := e.provider(provider); err != nil {
		return err
	}
	if err := e.pii.DeleteAPIKey(ctx, "api:key", userID, provider); err != nil {
		return err
	}
	if u, err := e.st.Q().User(ctx, userID); err == nil && u.ModelProvider == provider {
		if err := e.st.Q().SetModelProvider(ctx, userID, ""); err != nil {
			return err
		}
	}
	e.keyChanged(userID, provider)
	return nil
}

// UseProvider changes whose models a person's default models are.
func (e *Engine) UseProvider(ctx context.Context, userID, provider string) error {
	p, err := e.provider(provider)
	if err != nil {
		return err
	}
	if _, err := e.pii.APIKeyInfo(ctx, userID, provider); errors.Is(err, store.ErrNotFound) {
		return invalid("Save an %s API key first", p.Name())
	} else if err != nil {
		return err
	}
	if err := e.st.Q().SetModelProvider(ctx, userID, provider); err != nil {
		return err
	}
	e.Kick()
	return nil
}

// noteAnswer looks at an error answer from a provider and, when it is about
// the key, records it. The body is read and put back.
func (e *Engine) noteAnswer(ctx context.Context, p llm.Provider, userID, usedKey string, resp *http.Response) {
	if resp == nil || resp.StatusCode < 400 || resp.StatusCode >= 500 {
		return
	}
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	rest := resp.Body
	resp.Body = struct {
		io.Reader
		io.Closer
	}{io.MultiReader(bytes.NewReader(body), rest), rest}
	if standing, detail := p.Standing(resp.StatusCode, body); standing != llm.Unchanged {
		e.keyRefused(context.WithoutCancel(ctx), p, userID, usedKey, standing, detail)
	}
}

// keyRefused records that a provider no longer takes a person's key, tells
// them once, and lets the scheduler pause what the key was paying for.
func (e *Engine) keyRefused(ctx context.Context, p llm.Provider, userID, usedKey string, standing llm.Standing, detail string) {
	// The answer is about the key the request was sent with. If the person
	// has replaced it since, it says nothing about the one they have now.
	if now, err := e.pii.APIKeySecret(ctx, "engine", userID, p.ID()); err != nil || now != usedKey {
		return
	}
	changed, err := e.pii.SetAPIKeyStatus(ctx, userID, p.ID(), string(standing), clip(detail, 300))
	e.keys.forget(userID, p.ID())
	if err != nil || !changed {
		return
	}
	slog.Warn("an API key was refused", "user", userID, "provider", p.ID(), "standing", standing)
	title, body := "Your "+p.Name()+" API key was refused", p.Name()+" refused your API key, so work paid with it is paused. Replace it under Settings."
	if standing == llm.OutOfCredit {
		title, body = "Your "+p.Name()+" account is out of credit", "Work paid with your API key is paused. Add credit at "+p.Name()+", then press \"Check again\" under Settings."
	}
	e.notify.NotifyUser(ctx, userID, "/settings", "key", title, body)
	e.Kick()
}
