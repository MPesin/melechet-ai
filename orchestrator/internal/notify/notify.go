// Package notify is the one place notifications leave the backend. Channels
// are pluggable: web push today, Apple and Google push later.
package notify

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"

	webpush "github.com/SherClockHolmes/webpush-go"

	"melechetai/api"
	"melechetai/internal/hub"
	"melechetai/internal/store"
	"melechetai/internal/view"
)

// Channel delivers a notification outside the app, to the person it is for
// (n.UserID).
type Channel interface {
	Send(ctx context.Context, n store.Notification, url string)
}

type Notifier struct {
	st       *store.Store
	hub      *hub.Hub
	channels []Channel
}

func New(st *store.Store, h *hub.Hub, channels ...Channel) *Notifier {
	return &Notifier{st: st, hub: h, channels: channels}
}

// Notify tells the members of a ticket's project about it: it stores a
// notification for each, shows it in their open clients, and pushes it out.
func (n *Notifier) Notify(ctx context.Context, ticketID, kind, title, body string) {
	projectID, err := n.st.Q().ProjectOf(ctx, "ticket", ticketID)
	if err != nil {
		slog.Error("notification for an unknown ticket", "ticket", ticketID, "err", err)
		return
	}
	n.send(ctx, projectID, ticketID, "", kind, title, body)
}

// NotifyURL is Notify for something in a project that is not a ticket: it
// opens url.
func (n *Notifier) NotifyURL(ctx context.Context, projectID, url, kind, title, body string) {
	n.send(ctx, projectID, "", url, kind, title, body)
}

// active reports whether a person's account is open. A suspended account is
// told nothing, in the app or on its devices.
func (n *Notifier) active(ctx context.Context, userID string) bool {
	u, err := n.st.Q().User(ctx, userID)
	return err == nil && u.Status == "active"
}

// NotifyUser tells one person something that is theirs alone, such as the
// standing of their API key. It opens url.
func (n *Notifier) NotifyUser(ctx context.Context, userID, url, kind, title, body string) {
	ctx = context.WithoutCancel(ctx)
	if !n.active(ctx, userID) {
		return
	}
	row, err := n.st.Q().AddNotification(ctx, userID, nil, kind, title, body, &url)
	if err != nil {
		slog.Error("store notification", "err", err)
		return
	}
	v := view.Notification(row)
	n.hub.Publish(ctx, hub.User(userID), api.StreamEvent{Kind: api.StreamEventKindNotification, Notification: &v})
	for _, ch := range n.channels {
		go ch.Send(ctx, row, url)
	}
}

func (n *Notifier) send(ctx context.Context, projectID, ticketID, link, kind, title, body string) {
	ctx = context.WithoutCancel(ctx)
	members, err := n.st.Q().MemberIDs(ctx, projectID)
	if err != nil {
		slog.Error("notification recipients", "project", projectID, "err", err)
		return
	}
	var tid, stored *string
	url := "/"
	if ticketID != "" {
		tid = &ticketID
		url = "/tickets/" + ticketID
	} else if link != "" {
		stored, url = &link, link
	}
	for _, userID := range members {
		if !n.active(ctx, userID) {
			continue
		}
		row, err := n.st.Q().AddNotification(ctx, userID, tid, kind, title, body, stored)
		if err != nil {
			slog.Error("store notification", "err", err)
			continue
		}
		v := view.Notification(row)
		n.hub.Publish(ctx, hub.User(userID), api.StreamEvent{Kind: api.StreamEventKindNotification, Notification: &v, TicketId: v.TicketId})
		for _, ch := range n.channels {
			go ch.Send(ctx, row, url)
		}
	}
}

// WebPush is the browser push channel (VAPID).
type WebPush struct {
	st                 *store.Store
	PublicKey, private string
	subscriber         string
}

// NewWebPush loads the VAPID key pair, creating it on first start.
func NewWebPush(ctx context.Context, st *store.Store, subscriber string) (*WebPush, error) {
	q := st.Q()
	priv, err1 := q.Setting(ctx, "vapid_private")
	pub, err2 := q.Setting(ctx, "vapid_public")
	if err1 != nil || err2 != nil {
		var err error
		if priv, pub, err = webpush.GenerateVAPIDKeys(); err != nil {
			return nil, err
		}
		if err := q.SetSetting(ctx, "vapid_private", priv); err != nil {
			return nil, err
		}
		if err := q.SetSetting(ctx, "vapid_public", pub); err != nil {
			return nil, err
		}
	}
	return &WebPush{st: st, PublicKey: pub, private: priv, subscriber: subscriber}, nil
}

func (w *WebPush) Send(ctx context.Context, n store.Notification, url string) {
	subs, err := w.st.Q().PushSubscriptions(ctx, n.UserID)
	if err != nil {
		return
	}
	payload, _ := json.Marshal(map[string]string{"title": n.Title, "body": n.Body, "url": url})
	for _, s := range subs {
		var sub webpush.Subscription
		if err := json.Unmarshal(s.Data, &sub); err != nil {
			continue
		}
		resp, err := webpush.SendNotificationWithContext(ctx, payload, &sub, &webpush.Options{
			Subscriber: w.subscriber, VAPIDPublicKey: w.PublicKey, VAPIDPrivateKey: w.private, TTL: 3600,
		})
		if err != nil {
			slog.Warn("web push", "err", err)
			continue
		}
		resp.Body.Close()
		if resp.StatusCode == http.StatusGone || resp.StatusCode == http.StatusNotFound {
			_ = w.st.Q().DeletePushSubscription(ctx, s.Endpoint) // the browser unsubscribed
		}
	}
}
