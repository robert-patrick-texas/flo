package fake

import "github.com/robert-patrick-texas/flo/internal/model"
import "github.com/robert-patrick-texas/flo/internal/control"

// Each stand-in fits its interface.
var (
	_ model.Clock          = (*model.TestClock)(nil)
	_ model.Enricher       = Enricher{}
	_ model.FlowSink       = (*Sink)(nil)
	_ model.HealthSink     = (*Sink)(nil)
	_ model.CounterSink    = (*Sink)(nil)
	_ model.SettingsSource = Settings{}
	_ model.MergeRanges    = MergeRanges
	_ model.ExplainRange   = ExplainRange
	_ model.Directory      = Directory{}
	_ model.Importer       = Importer{}
	_ model.Querier        = Querier{}
	_ control.Collector    = (*Collector)(nil)
)
