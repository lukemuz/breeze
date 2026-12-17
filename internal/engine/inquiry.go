package engine

import (
	"context"
	"errors"

	"github.com/lukemuz/breeze/internal/legacy"
)

type InquiryCommand = legacy.InquiryCommand
type InquiryPreview = legacy.InquiryPreview

// Only status checks for previously submitted legacy inquiries are supported.
func (e *Engine) Inquire(ctx context.Context, id string, cmd InquiryCommand) (InquiryPreview, error) {
	var preview InquiryPreview
	if !e.inquiryMu.TryLock() {
		return preview, errors.New("another inquiry is running")
	}
	defer e.inquiryMu.Unlock()
	g, err := e.Goals.Get(id)
	if err != nil {
		return preview, err
	}
	if g.Inquiry == nil || g.Comparison == nil || g.LastRun == nil {
		return preview, errors.New("only an existing inquiry can be checked")
	}
	if err = e.ValidateGoal(g); err != nil {
		return preview, err
	}
	preview, err = legacy.CheckInquiry(ctx, e.DataDir, e.Goals, g, cmd)
	if err == nil && cmd.Approval != "" {
		e.GoalChanged(id)
	}
	return preview, err
}
