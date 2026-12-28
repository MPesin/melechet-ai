package store

import (
	"context"
	"encoding/json"
	"time"

	"github.com/jackc/pgx/v5"
)

// Brief is the customer's idea or specification for work larger than one
// ticket. Status is drafting (the manager is proposing tickets), review (the
// customer decides), approved (tickets open as earlier ones finish) or
// failed (no breakdown could be made).
type Brief struct {
	ID, ProjectID, Title, Body, Status, Summary string
	Questions, Uncovered                        []string
	Feedback, Error                             *string
	Attempt, MaxOpen                            int
	CreatedAt, UpdatedAt                        time.Time
	Files                                       []BriefFile
	Proposals                                   []Proposal
}

// BriefFile is an uploaded file. Content is only loaded by BriefFileContents.
type BriefFile struct {
	ID, Name, MediaType string
	Size                int
	Content             []byte
}

// Proposal is one ticket proposed from a brief. Status is proposed, dropped
// or opened (it has become a ticket).
type Proposal struct {
	ID, BriefID, Key, Title, Request, Source, Status string
	Position                                         int
	After                                            []string
	TicketID                                         *string
	OpenedAt                                         *time.Time
	// Derived from the ticket, once there is one.
	TicketNumber *int
	TicketStatus *string
}

const briefCols = `b.id, b.project_id, b.title, b.body_enc, b.status, b.summary, b.questions, b.uncovered, b.feedback, b.error, b.attempt, b.max_open, b.created_at, b.updated_at`

func (q Q) briefs(ctx context.Context, where string, args ...any) ([]Brief, error) {
	rows, err := q.q.Query(ctx, `select `+briefCols+` from briefs b `+where, args...)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Brief, error) {
		var b Brief
		var enc, questions, uncovered []byte
		if err := r.Scan(&b.ID, &b.ProjectID, &b.Title, &enc, &b.Status, &b.Summary, &questions, &uncovered,
			&b.Feedback, &b.Error, &b.Attempt, &b.MaxOpen, &b.CreatedAt, &b.UpdatedAt); err != nil {
			return b, err
		}
		plain, err := q.keys.OpenTranscript(enc)
		if err != nil {
			return b, err
		}
		b.Body = string(plain)
		_ = json.Unmarshal(questions, &b.Questions)
		_ = json.Unmarshal(uncovered, &b.Uncovered)
		return b, nil
	})
	if err != nil {
		return nil, err
	}
	for i := range list {
		if list[i].Files, err = q.briefFiles(ctx, list[i].ID); err != nil {
			return nil, err
		}
		if list[i].Proposals, err = q.Proposals(ctx, list[i].ID); err != nil {
			return nil, err
		}
	}
	return list, nil
}

func (q Q) briefFiles(ctx context.Context, briefID string) ([]BriefFile, error) {
	rows, err := q.q.Query(ctx, `select id, name, media_type, size from brief_files where brief_id=$1 order by created_at, name`, briefID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (BriefFile, error) {
		var f BriefFile
		return f, r.Scan(&f.ID, &f.Name, &f.MediaType, &f.Size)
	})
}

// BriefFileContents returns a brief's files with their contents.
func (q Q) BriefFileContents(ctx context.Context, briefID string) ([]BriefFile, error) {
	rows, err := q.q.Query(ctx, `select id, name, media_type, size, content_enc from brief_files where brief_id=$1 order by created_at, name`, briefID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (BriefFile, error) {
		var f BriefFile
		var enc []byte
		if err := r.Scan(&f.ID, &f.Name, &f.MediaType, &f.Size, &enc); err != nil {
			return f, err
		}
		var err error
		f.Content, err = q.keys.OpenTranscript(enc)
		return f, err
	})
}

// ProjectBriefs lists a project's briefs, newest first.
func (q Q) ProjectBriefs(ctx context.Context, projectID string) ([]Brief, error) {
	return q.briefs(ctx, `where project_id=$1 order by created_at desc`, projectID)
}

// ActiveBriefs are the briefs the engine has work to do on: a breakdown to
// draft, or approved proposals still to open.
func (q Q) ActiveBriefs(ctx context.Context) ([]Brief, error) {
	return q.briefs(ctx, `where status='drafting'
		or (status='approved' and exists(select 1 from proposals p where p.brief_id=b.id and p.status='proposed')) order by created_at`)
}

func (q Q) Brief(ctx context.Context, id string) (Brief, error) {
	list, err := q.briefs(ctx, `where id=$1`, id)
	if err != nil {
		return Brief{}, err
	}
	if len(list) == 0 {
		return Brief{}, ErrNotFound
	}
	return list[0], nil
}

// LockBrief holds a row lock on the brief until the transaction ends.
func (q Q) LockBrief(ctx context.Context, id string) (Brief, error) {
	if _, err := q.q.Exec(ctx, `select 1 from briefs where id=$1 for update`, id); err != nil {
		return Brief{}, err
	}
	return q.Brief(ctx, id)
}

// CreateBrief stores a brief and its files. Run it in a transaction.
func (q Q) CreateBrief(ctx context.Context, projectID, title, body string, files []BriefFile) (string, error) {
	var id string
	if err := q.q.QueryRow(ctx, `insert into briefs(project_id,title,body_enc) values($1,$2,$3) returning id`,
		projectID, title, q.keys.SealTranscript([]byte(body))).Scan(&id); err != nil {
		return "", err
	}
	for _, f := range files {
		if _, err := q.q.Exec(ctx, `insert into brief_files(brief_id,name,media_type,size,content_enc) values($1,$2,$3,$4,$5)`,
			id, f.Name, f.MediaType, len(f.Content), q.keys.SealTranscript(f.Content)); err != nil {
			return "", err
		}
	}
	return id, nil
}

func (q Q) DeleteBrief(ctx context.Context, id string) error {
	_, err := q.q.Exec(ctx, `delete from briefs where id=$1`, id)
	return err
}

// BriefPatch lists the columns an update may change. Nil fields are left alone.
type BriefPatch struct {
	Status, Title                    *string
	Attempt, MaxOpen                 *int
	Feedback, Error                  *string
	SetFeedback, SetError            bool
}

func (q Q) UpdateBrief(ctx context.Context, id string, p BriefPatch) error {
	_, err := q.q.Exec(ctx, `update briefs set status=coalesce($2,status), title=coalesce($3,title), attempt=coalesce($4,attempt),
		max_open=coalesce($5,max_open),
		feedback=case when $6 then $7 else feedback end,
		error=case when $8 then $9 else error end,
		updated_at=now() where id=$1`,
		id, p.Status, p.Title, p.Attempt, p.MaxOpen, p.SetFeedback, p.Feedback, p.SetError, p.Error)
	return err
}

// Breakdown is what the manager proposed from a brief.
type Breakdown struct {
	Title, Summary       string
	Questions, Uncovered []string
	Proposals            []Proposal
}

// SaveBreakdown replaces the brief's proposals that have not become tickets
// and puts the brief up for review. Run it in a transaction.
func (q Q) SaveBreakdown(ctx context.Context, briefID string, bd Breakdown) error {
	if _, err := q.q.Exec(ctx, `delete from proposals where brief_id=$1 and status<>'opened'`, briefID); err != nil {
		return err
	}
	for i, p := range bd.Proposals {
		if _, err := q.q.Exec(ctx, `insert into proposals(brief_id,key,position,title,request,source,after) values($1,$2,$3,$4,$5,$6,$7)`,
			briefID, p.Key, i+1, p.Title, p.Request, p.Source, nonNil(p.After)); err != nil {
			return err
		}
	}
	questions, _ := json.Marshal(nonNil(bd.Questions))
	uncovered, _ := json.Marshal(nonNil(bd.Uncovered))
	_, err := q.q.Exec(ctx, `update briefs set status='review', title=case when $2<>'' then $2 else title end, summary=$3,
		questions=$4, uncovered=$5, feedback=null, error=null, attempt=0, updated_at=now() where id=$1`,
		briefID, bd.Title, bd.Summary, questions, uncovered)
	return err
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

const proposalCols = `p.id, p.brief_id, p.key, p.position, p.title, p.request, p.source, p.after, p.status, p.ticket_id, p.opened_at, t.number, t.status`

func scanProposal(r pgx.Row) (Proposal, error) {
	var p Proposal
	err := r.Scan(&p.ID, &p.BriefID, &p.Key, &p.Position, &p.Title, &p.Request, &p.Source, &p.After, &p.Status, &p.TicketID, &p.OpenedAt,
		&p.TicketNumber, &p.TicketStatus)
	return p, notFound(err)
}

// Proposals lists a brief's proposals in their order.
func (q Q) Proposals(ctx context.Context, briefID string) ([]Proposal, error) {
	rows, err := q.q.Query(ctx, `select `+proposalCols+` from proposals p left join tickets t on t.id=p.ticket_id
		where p.brief_id=$1 order by p.position, p.key`, briefID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (Proposal, error) { return scanProposal(r) })
}

func (q Q) Proposal(ctx context.Context, id string) (Proposal, error) {
	return scanProposal(q.q.QueryRow(ctx, `select `+proposalCols+` from proposals p left join tickets t on t.id=p.ticket_id where p.id=$1`, id))
}

// AddProposal appends a proposal to the end of the brief's list.
func (q Q) AddProposal(ctx context.Context, p Proposal) (string, error) {
	var id string
	err := q.q.QueryRow(ctx, `insert into proposals(brief_id,key,position,title,request,source,after)
		values($1,$2,(select coalesce(max(position),0)+1 from proposals where brief_id=$1),$3,$4,$5,$6) returning id`,
		p.BriefID, p.Key, p.Title, p.Request, p.Source, nonNil(p.After)).Scan(&id)
	return id, err
}

// SaveProposal writes a proposal's editable columns and its status.
func (q Q) SaveProposal(ctx context.Context, p Proposal) error {
	_, err := q.q.Exec(ctx, `update proposals set title=$2, request=$3, after=$4, status=$5 where id=$1`,
		p.ID, p.Title, p.Request, nonNil(p.After), p.Status)
	return err
}

// SetProposalPositions numbers the brief's proposals in the given key order.
func (q Q) SetProposalPositions(ctx context.Context, briefID string, keys []string) error {
	for i, k := range keys {
		if _, err := q.q.Exec(ctx, `update proposals set position=$3 where brief_id=$1 and key=$2`, briefID, k, i+1); err != nil {
			return err
		}
	}
	return nil
}

// OpenedProposal records the ticket a proposal became.
func (q Q) OpenedProposal(ctx context.Context, id, ticketID string) error {
	_, err := q.q.Exec(ctx, `update proposals set status='opened', ticket_id=$2, opened_at=now() where id=$1`, id, ticketID)
	if err != nil {
		return err
	}
	_, err = q.q.Exec(ctx, `update tickets set proposal_id=$1 where id=$2`, id, ticketID)
	return err
}

// TicketProposal is the proposal a ticket was opened from, if any.
func (q Q) TicketProposal(ctx context.Context, ticketID string) (Proposal, error) {
	return scanProposal(q.q.QueryRow(ctx, `select `+proposalCols+` from proposals p left join tickets t on t.id=p.ticket_id
		where p.ticket_id=$1`, ticketID))
}

// ProposalState says where one proposal stands. State is one of:
//   - proposed, dropped: while the brief is drafted or reviewed (dropped also later)
//   - waiting: approved, but proposals in WaitsFor are not done yet
//   - next: may open as soon as fewer than MaxOpen of the brief's tickets are open
//   - open: its ticket is open (being worked on, waiting for the customer, or failed)
//   - done, cancelled: its ticket ended
type ProposalState struct {
	State    string
	WaitsFor []string
}

// States works out every proposal's state. The engine opens tickets from it
// and clients show it, so both follow one rule: a proposal waits until every
// proposal it comes after is done, cancelled or dropped.
func (b Brief) States() map[string]ProposalState {
	out := make(map[string]ProposalState, len(b.Proposals))
	byKey := map[string]Proposal{}
	for _, p := range b.Proposals {
		byKey[p.Key] = p
	}
	ended := func(p Proposal) (string, bool) {
		switch {
		case p.Status == "dropped":
			return "dropped", true
		case p.Status != "opened":
			return "", false
		case p.TicketStatus == nil || *p.TicketStatus == "done":
			return "done", true
		case *p.TicketStatus == "cancelled":
			return "cancelled", true
		}
		return "open", false
	}
	for _, p := range b.Proposals {
		if s, _ := ended(p); s != "" {
			out[p.Key] = ProposalState{State: s}
			continue
		}
		if b.Status != "approved" {
			out[p.Key] = ProposalState{State: "proposed"}
			continue
		}
		var waits []string
		for _, k := range p.After {
			if o, ok := byKey[k]; ok {
				if _, fin := ended(o); !fin {
					waits = append(waits, k)
				}
			}
		}
		if len(waits) > 0 {
			out[p.Key] = ProposalState{State: "waiting", WaitsFor: waits}
		} else {
			out[p.Key] = ProposalState{State: "next"}
		}
	}
	return out
}
