package view

import (
	"melechetai/api"
	"melechetai/internal/store"
)

// Brief is a brief with each proposal's state, worked out by the same rule
// the engine opens tickets by.
func Brief(b store.Brief) api.Brief {
	states := b.States()
	out := api.Brief{Id: ID(b.ID), ProjectId: ID(b.ProjectID), Title: b.Title, Body: b.Body, Status: api.BriefStatus(b.Status),
		NeedsYou: b.Status == "review" || b.Status == "failed", Summary: b.Summary,
		Questions: nonNil(b.Questions), Uncovered: nonNil(b.Uncovered), Feedback: b.Feedback, Error: b.Error, MaxOpen: b.MaxOpen,
		Files: []api.BriefFile{}, Proposals: []api.Proposal{}, CreatedAt: b.CreatedAt, UpdatedAt: b.UpdatedAt}
	if b.Status != "drafting" {
		out.Feedback = nil
	}
	for _, f := range b.Files {
		out.Files = append(out.Files, api.BriefFile{Id: ID(f.ID), Name: f.Name, MediaType: f.MediaType, Size: f.Size})
	}
	for _, p := range b.Proposals {
		s := states[p.Key]
		v := api.Proposal{Id: ID(p.ID), BriefId: ID(p.BriefID), Key: p.Key, Title: p.Title, Request: p.Request, Source: p.Source,
			After: nonNil(p.After), State: api.ProposalState(s.State), WaitsFor: nonNil(s.WaitsFor),
			Editable: p.Status != "opened" && (b.Status == "review" || b.Status == "approved"),
			TicketId: optID(p.TicketID), TicketNumber: p.TicketNumber}
		if p.TicketStatus != nil {
			ts := api.TicketStatus(*p.TicketStatus)
			v.TicketStatus = &ts
		}
		out.Proposals = append(out.Proposals, v)
		switch s.State {
		case "dropped":
			continue
		case "done", "cancelled":
			out.Progress.Done++
		case "open":
			out.Progress.Open++
		default:
			out.Progress.Waiting++
		}
		out.Progress.Total++
	}
	return out
}

// TicketBrief says which brief a ticket was opened from.
func TicketBrief(b store.Brief, p store.Proposal) *api.TicketBrief {
	tb := &api.TicketBrief{BriefId: ID(b.ID), Title: b.Title, Key: p.Key}
	if p.Source != "" {
		tb.Source = &p.Source
	}
	return tb
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}
