package legacy

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/lukemuz/breeze/internal/briefing"
	"github.com/lukemuz/breeze/internal/connectors"
	"github.com/lukemuz/breeze/internal/goals"
)

type InquiryCommand struct {
	Connector string `json:"connector"`
	Approval  string `json:"approval"`
}
type InquiryPreview struct {
	Token  string `json:"token"`
	Input  string `json:"input"`
	Target string `json:"target"`
}

func CheckInquiry(ctx context.Context, dir string, store *goals.Store, g goals.Goal, cmd InquiryCommand) (InquiryPreview, error) {
	var preview InquiryPreview
	c, err := connectors.Get(dir, cmd.Connector)
	if err != nil || c.Tool != "fare_inquiry" {
		return preview, errors.New("choose a trusted fare_inquiry connector")
	}
	record := *g.Inquiry
	if record.Connector != c.ID || record.Revision != c.Revision() || (record.Status != "uncertain" && record.Status != "pending") {
		return preview, errors.New("request already resolved or connector changed")
	}
	args := map[string]string{"operation": "status", "request_id": record.ID}
	raw, err := json.MarshalIndent(args, "", "  ")
	if err != nil {
		return preview, err
	}
	input, err := connectors.Arguments(string(raw))
	if err != nil {
		return preview, err
	}
	preview = InquiryPreview{Target: c.ID + " · " + c.Tool, Input: input, Token: briefing.Key(record, c.Revision(), input)}
	if cmd.Approval == "" {
		return preview, nil
	}
	if cmd.Approval != preview.Token {
		return preview, errors.New("request changed. Review again")
	}
	result, err := c.Call(ctx, preview.Input)
	record.At = time.Now().UTC()
	record.Problem = ""
	var reply struct {
		ID        string `json:"request_id"`
		Status    string `json:"status"`
		Reference string `json:"reference"`
	}
	if err != nil || json.Unmarshal([]byte(result), &reply) != nil || reply.ID != record.ID {
		record.Problem = "No matching response. Check status before taking any other action."
	} else {
		switch reply.Status {
		case "pending":
			record.Status = "pending"
		case "confirmed", "declined":
			if strings.TrimSpace(reply.Reference) == "" || len(reply.Reference) > 300 {
				record.Problem = "Provider supplied no usable reference."
			} else {
				record.Status = reply.Status
				record.Reference = reply.Reference
			}
		default:
			record.Problem = "Unknown response. Check status with the provider."
		}
	}
	err = store.UpdateInquiryStatus(g.ID, record)
	return preview, err
}
