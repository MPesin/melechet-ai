package store

import (
	"context"
	"fmt"
)

// Who pays. A ticket, a brief and a schedule each name one person whose API
// key pays for their model calls; with none named it is the project's owner.

var payerTables = map[string]string{"ticket": "tickets", "brief": "briefs", "schedule": "schedules"}

// SetPayer records whose key pays for a ticket, brief or schedule.
func (q Q) SetPayer(ctx context.Context, kind, id, userID string) error {
	table, ok := payerTables[kind]
	if !ok {
		return fmt.Errorf("nothing of kind %q has a payer", kind)
	}
	_, err := q.q.Exec(ctx, `update `+table+` set payer_user_id=$2 where id=$1`, id, userID)
	return err
}

// Payer returns whose key pays for a ticket, brief, schedule or agent run.
func (q Q) Payer(ctx context.Context, kind, id string) (string, error) {
	var sql string
	switch kind {
	case "ticket", "brief", "schedule":
		sql = `select coalesce(x.payer_user_id, p.owner_user_id) from ` + payerTables[kind] + ` x join projects p on p.id=x.project_id where x.id=$1`
	case "run":
		sql = `select coalesce(t.payer_user_id, s.payer_user_id, p.owner_user_id) from agent_runs r
			join projects p on p.id=r.project_id
			left join tickets t on t.id=r.ticket_id
			left join schedule_runs sr on sr.id=r.schedule_run_id
			left join schedules s on s.id=sr.schedule_id
			where r.id=$1`
	default:
		return "", fmt.Errorf("nothing of kind %q has a payer", kind)
	}
	var userID string
	err := q.q.QueryRow(ctx, sql, id).Scan(&userID)
	return userID, notFound(err)
}

// ClearPayer hands what a person was paying for in a project to its owner.
// It is used when the person leaves the project.
func (q Q) ClearPayer(ctx context.Context, projectID, userID string) error {
	for _, table := range payerTables {
		if _, err := q.q.Exec(ctx, `update `+table+` set payer_user_id=null where project_id=$1 and payer_user_id=$2`, projectID, userID); err != nil {
			return err
		}
	}
	return nil
}
