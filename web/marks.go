package web

import (
	"context"
	"errors"
	"strings"
	"time"
)

// MarkStore keeps company notes separate from individual searches.
type MarkStore interface {
	ListMarks(context.Context) ([]PlaceMark, error)
	SaveMark(context.Context, PlaceMark) error
}

const (
	MarkContacted     = "contacted"
	MarkDoNotContact  = "do_not_contact"
	maxMarkKeyLength  = 2000
	maxMarkNoteLength = 1000
)

// PlaceMark is a note kept on a company across every search.
// Key is the Google Maps link, or a fallback built from the name and coordinates.
type PlaceMark struct {
	Key        string `json:"key"`
	Status     string `json:"status"`
	Note       string `json:"note"`
	CallbackOn string `json:"callback_on"`
}

func (m *PlaceMark) Normalize() {
	m.Key = strings.TrimSpace(m.Key)
	m.Status = strings.TrimSpace(m.Status)
	m.Note = strings.TrimSpace(m.Note)
	m.CallbackOn = strings.TrimSpace(m.CallbackOn)
}

func (m PlaceMark) Validate() error {
	if m.Key == "" {
		return errors.New("missing key")
	}

	if len(m.Key) > maxMarkKeyLength {
		return errors.New("key too long")
	}

	switch m.Status {
	case "", MarkContacted, MarkDoNotContact:
	default:
		return errors.New("invalid status")
	}

	if len(m.Note) > maxMarkNoteLength {
		return errors.New("note too long")
	}

	if m.CallbackOn != "" {
		if _, err := time.Parse("2006-01-02", m.CallbackOn); err != nil {
			return errors.New("invalid callback date")
		}
	}

	return nil
}

// Empty reports a mark that should be removed.
func (m PlaceMark) Empty() bool {
	return m.Status == "" && m.Note == "" && m.CallbackOn == ""
}

func (s *Service) ListMarks(ctx context.Context) ([]PlaceMark, error) {
	store, ok := s.repo.(MarkStore)
	if !ok {
		return []PlaceMark{}, nil
	}

	marks, err := store.ListMarks(ctx)
	if err != nil {
		return nil, err
	}

	if marks == nil {
		return []PlaceMark{}, nil
	}

	return marks, nil
}

func (s *Service) SaveMark(ctx context.Context, mark PlaceMark) error {
	store, ok := s.repo.(MarkStore)
	if !ok {
		return errors.New("marks unavailable")
	}

	return store.SaveMark(ctx, mark)
}
