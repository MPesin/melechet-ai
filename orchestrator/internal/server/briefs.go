package server

import (
	"net/http"

	"melechetai/api"
	"melechetai/internal/engine"
	"melechetai/internal/view"
)

func (s *Server) ListBriefs(w http.ResponseWriter, r *http.Request, id api.ProjectId) {
	rows, err := s.st.Q().ProjectBriefs(r.Context(), id.String())
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, list(rows, view.Brief))
}

// briefBodyLimit allows the files of one brief, base64-encoded, in one request.
const briefBodyLimit = 36 << 20

func (s *Server) CreateBrief(w http.ResponseWriter, r *http.Request, id api.ProjectId) {
	in, ok := decodeLimit[api.BriefCreate](w, r, briefBodyLimit)
	if !ok {
		return
	}
	var files []engine.NewBriefFile
	if in.Files != nil {
		for _, f := range *in.Files {
			files = append(files, engine.NewBriefFile{Name: f.Name, MediaType: deref(f.MediaType), Content: f.Data})
		}
	}
	b, err := s.eng.CreateBrief(r.Context(), id.String(), deref(in.Title), deref(in.Body), files)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, view.Brief(b))
}

func (s *Server) writeBrief(w http.ResponseWriter, r *http.Request, status int, id string) {
	b, err := s.st.Q().Brief(r.Context(), id)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, status, view.Brief(b))
}

func (s *Server) GetBrief(w http.ResponseWriter, r *http.Request, id api.BriefId) {
	s.writeBrief(w, r, http.StatusOK, id.String())
}

func (s *Server) UpdateBrief(w http.ResponseWriter, r *http.Request, id api.BriefId) {
	in, ok := decode[api.BriefUpdate](w, r)
	if !ok {
		return
	}
	var order []string
	if in.Order != nil {
		order = *in.Order
		if order == nil {
			order = []string{}
		}
	}
	if err := s.eng.BriefSettings(r.Context(), id.String(), in.MaxOpen, order); err != nil {
		fail(w, err)
		return
	}
	s.writeBrief(w, r, http.StatusOK, id.String())
}

func (s *Server) DeleteBrief(w http.ResponseWriter, r *http.Request, id api.BriefId) {
	if err := s.eng.DiscardBrief(r.Context(), id.String()); err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) ReviewBrief(w http.ResponseWriter, r *http.Request, id api.BriefId) {
	in, ok := decode[api.ReviewInput](w, r)
	if !ok {
		return
	}
	if err := s.eng.ReviewBrief(r.Context(), id.String(), in.Approve, deref(in.Feedback)); err != nil {
		fail(w, err)
		return
	}
	s.writeBrief(w, r, http.StatusOK, id.String())
}

func (s *Server) RetryBrief(w http.ResponseWriter, r *http.Request, id api.BriefId) {
	if err := s.eng.RetryBrief(r.Context(), id.String()); err != nil {
		fail(w, err)
		return
	}
	s.writeBrief(w, r, http.StatusOK, id.String())
}

func proposalEdit(in api.ProposalInput) engine.ProposalEdit {
	return engine.ProposalEdit{Title: in.Title, Request: in.Request, After: in.After, Dropped: in.Dropped}
}

func (s *Server) AddProposal(w http.ResponseWriter, r *http.Request, id api.BriefId) {
	in, ok := decode[api.ProposalInput](w, r)
	if !ok {
		return
	}
	if in.Title == nil || in.Request == nil {
		writeError(w, http.StatusBadRequest, "a ticket needs a title and a request")
		return
	}
	if _, err := s.eng.AddProposal(r.Context(), id.String(), proposalEdit(in)); err != nil {
		fail(w, err)
		return
	}
	s.writeBrief(w, r, http.StatusCreated, id.String())
}

func (s *Server) UpdateProposal(w http.ResponseWriter, r *http.Request, id api.ProposalId) {
	in, ok := decode[api.ProposalInput](w, r)
	if !ok {
		return
	}
	p, err := s.eng.UpdateProposal(r.Context(), id.String(), proposalEdit(in))
	if err != nil {
		fail(w, err)
		return
	}
	s.writeBrief(w, r, http.StatusOK, p.BriefID)
}

func (s *Server) StartProposal(w http.ResponseWriter, r *http.Request, id api.ProposalId) {
	t, err := s.eng.StartProposal(r.Context(), id.String())
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, view.Ticket(t))
}
