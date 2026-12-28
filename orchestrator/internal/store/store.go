// Package store is the PostgreSQL data layer. PostgreSQL is the source of truth.
package store

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"sort"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"melechetai/internal/secure"
)

//go:embed migrations/*.sql
var migrations embed.FS

//go:embed piimigrations/*.sql
var piiMigrations embed.FS

// ErrNotFound is returned when a row does not exist.
var ErrNotFound = errors.New("not found")

// Store wraps the app_public database.
type Store struct {
	db   *pgxpool.Pool
	keys *secure.Keys
}

// querier is satisfied by the pool and by a transaction.
type querier interface {
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
	Query(context.Context, string, ...any) (pgx.Rows, error)
	QueryRow(context.Context, string, ...any) pgx.Row
}

func connect(ctx context.Context, url string) (*pgxpool.Pool, error) {
	var pool *pgxpool.Pool
	var err error
	for attempt := 0; attempt < 30; attempt++ {
		if pool, err = pgxpool.New(ctx, url); err == nil {
			if err = pool.Ping(ctx); err == nil {
				return pool, nil
			}
			pool.Close()
		}
		time.Sleep(time.Second)
	}
	return nil, fmt.Errorf("connect to database: %w", err)
}

func migrate(ctx context.Context, db *pgxpool.Pool, files fs.FS, dir string) error {
	if _, err := db.Exec(ctx, `create table if not exists schema_migrations (name text primary key, applied_at timestamptz not null default now())`); err != nil {
		return err
	}
	entries, err := fs.ReadDir(files, dir)
	if err != nil {
		return err
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })
	for _, e := range entries {
		var done bool
		if err := db.QueryRow(ctx, `select exists(select 1 from schema_migrations where name=$1)`, e.Name()).Scan(&done); err != nil {
			return err
		}
		if done {
			continue
		}
		sql, err := fs.ReadFile(files, dir+"/"+e.Name())
		if err != nil {
			return err
		}
		tx, err := db.Begin(ctx)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, string(sql)); err != nil {
			tx.Rollback(ctx)
			return fmt.Errorf("migration %s: %w", e.Name(), err)
		}
		if _, err := tx.Exec(ctx, `insert into schema_migrations(name) values($1)`, e.Name()); err != nil {
			tx.Rollback(ctx)
			return err
		}
		if err := tx.Commit(ctx); err != nil {
			return err
		}
	}
	return nil
}

// Open connects to app_public and applies migrations.
func Open(ctx context.Context, url string, keys *secure.Keys) (*Store, error) {
	db, err := connect(ctx, url)
	if err != nil {
		return nil, err
	}
	if err := migrate(ctx, db, migrations, "migrations"); err != nil {
		return nil, err
	}
	return &Store{db: db, keys: keys}, nil
}

func (s *Store) Close() { s.db.Close() }

// Tx runs fn in a transaction.
func (s *Store) Tx(ctx context.Context, fn func(q Q) error) error {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if err := fn(Q{q: tx, keys: s.keys}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// Q runs queries against the pool or a transaction.
type Q struct {
	q    querier
	keys *secure.Keys
}

// Q returns a query handle on the pool.
func (s *Store) Q() Q { return Q{q: s.db, keys: s.keys} }

func notFound(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	return err
}

// --- settings ---

func (q Q) Setting(ctx context.Context, key string) (string, error) {
	var v string
	err := q.q.QueryRow(ctx, `select value from settings where key=$1`, key).Scan(&v)
	return v, notFound(err)
}

func (q Q) SetSetting(ctx context.Context, key, value string) error {
	_, err := q.q.Exec(ctx, `insert into settings(key,value) values($1,$2) on conflict (key) do update set value=excluded.value`, key, value)
	return err
}

// --- users and sessions ---

func (q Q) CreateSession(ctx context.Context, tokenHash []byte, userID string, ttl time.Duration) error {
	_, err := q.q.Exec(ctx, `insert into sessions(token_hash,user_id,expires_at) values($1,$2,$3)`, tokenHash, userID, time.Now().Add(ttl))
	return err
}

// SessionUser is whose session this is, and whether their account is active.
func (q Q) SessionUser(ctx context.Context, tokenHash []byte) (id string, active bool, err error) {
	err = q.q.QueryRow(ctx, `select s.user_id, u.status = 'active' from sessions s join users u on u.id = s.user_id
		where s.token_hash=$1 and s.expires_at > now()`, tokenHash).Scan(&id, &active)
	return id, active, notFound(err)
}

func (q Q) DeleteSession(ctx context.Context, tokenHash []byte) error {
	_, err := q.q.Exec(ctx, `delete from sessions where token_hash=$1`, tokenHash)
	return err
}

func (q Q) DeleteExpiredSessions(ctx context.Context) error {
	_, err := q.q.Exec(ctx, `delete from sessions where expires_at < now()`)
	return err
}

// --- projects ---

type Project struct {
	ID, Name, Slug, Description, TestCommand string
	OwnerUserID                              string
	BudgetUSD, SpentUSD                      float64
	CreatedAt                                time.Time
	// Role is the asking person's role, set only by ProjectsFor and ProjectFor.
	Role string
}

const projectCols = `p.id, p.name, p.slug, p.description, p.test_command, p.owner_user_id, p.budget_usd::float8,
	(coalesce((select sum(cost_usd) from agent_runs r where r.project_id=p.id),0)
		+ coalesce((select sum(cost_usd) from chat_calls c where c.project_id=p.id),0))::float8, p.created_at`

func scanProject(row pgx.Row) (Project, error) {
	var p Project
	err := row.Scan(&p.ID, &p.Name, &p.Slug, &p.Description, &p.TestCommand, &p.OwnerUserID, &p.BudgetUSD, &p.SpentUSD, &p.CreatedAt)
	return p, notFound(err)
}

func scanProjectRole(row pgx.Row) (Project, error) {
	var p Project
	err := row.Scan(&p.ID, &p.Name, &p.Slug, &p.Description, &p.TestCommand, &p.OwnerUserID, &p.BudgetUSD, &p.SpentUSD, &p.CreatedAt, &p.Role)
	return p, notFound(err)
}

// ProjectsFor are the projects a person is a member of, newest first.
func (q Q) ProjectsFor(ctx context.Context, userID string) ([]Project, error) {
	rows, err := q.q.Query(ctx, `select `+projectCols+`, m.role from projects p
		join project_members m on m.project_id=p.id and m.user_id=$1 order by p.created_at desc`, userID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (Project, error) { return scanProjectRole(r) })
}

// TicketState is how many of a project's tickets share a status and are, or
// are not, paused. What a state means to the customer is view.Queue's to say.
type TicketState struct {
	Status string
	Paused bool
	Count  int
}

// TicketStates counts the tickets of several projects at once, by project ID.
// It checks no access: pass only projects the caller may see.
func (q Q) TicketStates(ctx context.Context, projectIDs []string) (map[string][]TicketState, error) {
	rows, err := q.q.Query(ctx, `select project_id, status, paused_reason is not null, count(*) from tickets
		where project_id = any($1::uuid[]) group by 1, 2, 3`, projectIDs)
	if err != nil {
		return nil, err
	}
	out := map[string][]TicketState{}
	var id string
	var s TicketState
	_, err = pgx.ForEachRow(rows, []any{&id, &s.Status, &s.Paused, &s.Count}, func() error {
		out[id] = append(out[id], s)
		return nil
	})
	return out, err
}

// ProjectFor is a project as one of its members sees it.
func (q Q) ProjectFor(ctx context.Context, userID, id string) (Project, error) {
	return scanProjectRole(q.q.QueryRow(ctx, `select `+projectCols+`, m.role from projects p
		join project_members m on m.project_id=p.id and m.user_id=$1 where p.id=$2`, userID, id))
}

// SharedProjects are the projects every member of projectID may see: what a
// briefing posted in projectID may cover without telling anyone about a
// project they are not in. projectID itself is first.
func (q Q) SharedProjects(ctx context.Context, projectID string) ([]Project, error) {
	rows, err := q.q.Query(ctx, `select `+projectCols+` from projects p
		where not exists (select 1 from project_members m where m.project_id=$1
			and not exists (select 1 from project_members o where o.project_id=p.id and o.user_id=m.user_id))
		order by (p.id<>$1), p.created_at desc`, projectID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (Project, error) { return scanProject(r) })
}

func (q Q) Project(ctx context.Context, id string) (Project, error) {
	return scanProject(q.q.QueryRow(ctx, `select `+projectCols+` from projects p where p.id=$1`, id))
}

// CreateProject makes a project that belongs to ownerID, who becomes its
// first member.
func (q Q) CreateProject(ctx context.Context, ownerID, name, slug, description, testCommand string, budget float64) (Project, error) {
	var id string
	if err := q.q.QueryRow(ctx, `with p as (insert into projects(owner_user_id,name,slug,description,test_command,budget_usd)
			values($1,$2,$3,$4,$5,$6) returning id),
		m as (insert into project_members(project_id,user_id,role) select id, $1, 'owner' from p)
		select id from p`, ownerID, name, slug, description, testCommand, budget).Scan(&id); err != nil {
		return Project{}, err
	}
	return q.ProjectFor(ctx, ownerID, id)
}

// SlugTaken reports whether this owner already has a project with the slug.
func (q Q) SlugTaken(ctx context.Context, ownerID, slug string) (bool, error) {
	var taken bool
	err := q.q.QueryRow(ctx, `select exists(select 1 from projects where owner_user_id=$1 and slug=$2)`, ownerID, slug).Scan(&taken)
	return taken, err
}

func (q Q) UpdateProject(ctx context.Context, id string, name, description, testCommand *string, budget *float64) error {
	_, err := q.q.Exec(ctx, `update projects set name=coalesce($2,name), description=coalesce($3,description),
		test_command=coalesce($4,test_command), budget_usd=coalesce($5,budget_usd) where id=$1`, id, name, description, testCommand, budget)
	return err
}

func (q Q) DeleteProject(ctx context.Context, id string) error {
	_, err := q.q.Exec(ctx, `delete from projects where id=$1`, id)
	return err
}

type Memory struct {
	ID, Body, Source string
	CreatedAt        time.Time
}

func (q Q) Memory(ctx context.Context, projectID string) ([]Memory, error) {
	rows, err := q.q.Query(ctx, `select id, body, source, created_at from project_memory where project_id=$1 order by created_at`, projectID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (Memory, error) {
		var m Memory
		return m, r.Scan(&m.ID, &m.Body, &m.Source, &m.CreatedAt)
	})
}

func (q Q) AddMemory(ctx context.Context, projectID, body, source string) (Memory, error) {
	m := Memory{Body: body, Source: source}
	err := q.q.QueryRow(ctx, `insert into project_memory(project_id,body,source) values($1,$2,$3) returning id, created_at`,
		projectID, body, source).Scan(&m.ID, &m.CreatedAt)
	return m, err
}

func (q Q) DeleteMemory(ctx context.Context, projectID, id string) error {
	_, err := q.q.Exec(ctx, `delete from project_memory where id=$1 and project_id=$2`, id, projectID)
	return err
}
