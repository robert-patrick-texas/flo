package query

import (
	"context"
	"io"
	"net/netip"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/model"
)

func (q *Querier) Flows(context.Context, model.Viewer, model.FlowQuery) (*model.FlowPage, error) {
	return nil, nil
}
func (q *Querier) Conversations(context.Context, model.Viewer, model.ConversationQuery) (*model.ConversationPage, error) {
	return nil, nil
}
func (q *Querier) Export(context.Context, model.Viewer, apitypes.ExportRequest, io.Writer) (int64, error) {
	return 0, nil
}
func (q *Querier) Parse(context.Context, model.Viewer, string) (*model.Parsed, error) {
	return nil, nil
}
func (q *Querier) Suggest(context.Context, model.Viewer, string) (*model.Suggestions, error) {
	return nil, nil
}
func (q *Querier) ExplainAddress(context.Context, model.Viewer, netip.Addr) (*model.AddressExplained, error) {
	return nil, nil
}
func (q *Querier) ExplainInterface(context.Context, model.Viewer, int64, time.Time) (*model.InterfaceExplained, error) {
	return nil, nil
}
