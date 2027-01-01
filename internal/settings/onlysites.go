package settings

import (
	"context"
	"slices"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/counting"
)

// checkOnly looks at the sites whose traffic alone enters at an interface (D-86). They go with the roles hosts and cloud: with another role the interface
// keeps none, so that they do not come back unseen with a later role. It warns where nothing would count then, or something twice.
func (m *mistakes) checkOnly(ctx context.Context, tx *Tx, old *apitypes.Interface, in *apitypes.InterfaceInput) error {
	given := in.OnlySites != nil
	if !given {
		in.OnlySites = append([]int64{}, old.OnlySites...) // the column takes no NULL
	}
	if in.Role != "hosts" && in.Role != "cloud" {
		if given && len(in.OnlySites) > 0 {
			m.add("only_sites", "goes with the role Users and servers (hosts), or cloud. Give the interface one of the two, or leave the sites out")
		}
		in.OnlySites = []int64{}
		return nil
	}
	for i, id := range in.OnlySites {
		if slices.Contains(in.OnlySites[:i], id) {
			m.add("only_sites", "names the same site twice")
			return nil
		}
		if err := m.exists(ctx, tx, "only_sites", "site", "site", &id); err != nil || len(*m) > 0 {
			return err
		}
	}
	if len(in.OnlySites) == 0 || slices.Equal(in.OnlySites, old.OnlySites) {
		return nil
	}
	return tx.warnOnly(ctx, old, in)
}

func (tx *Tx) warnOnly(ctx context.Context, old *apitypes.Interface, in *apitypes.InterfaceInput) error {
	name := old.Name + " of " + old.Router.Name
	if len(in.Addresses) == 0 {
		tx.Warn("%s has no addresses. Another router that hands traffic on to it then counts that too. Give the addresses, or this traffic counts twice.", name)
	}
	if in.Role == "hosts" && old.Site.Id != "" && !slices.Contains(in.OnlySites, refID(old.Site)) {
		tx.Warn("%s is not among the sites of %s. What its own hosts send there does not count. Add it, if they are on this network.", old.Site.Name, name)
	}
	walled, err := list[struct {
		Code     string
		Gateways []string
	}](ctx, tx, `SELECT jsonb_build_object('Code', s.code, 'Gateways', jsonb_agg(b.code ORDER BY g.place)) FROM site s JOIN site_gateway g ON g.site_id = s.id JOIN site b ON b.id = g.gateway_id
		WHERE s.id = ANY($1) GROUP BY s.code ORDER BY s.code`, in.OnlySites)
	for _, x := range walled {
		tx.Warn("%s", counting.OnlyFrom(x.Code, x.Gateways...))
	}
	return err
}
