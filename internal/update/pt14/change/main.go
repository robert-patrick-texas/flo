// Change adds to the settings of a server as flo-api does, for the test of an update. run.sh builds it from the source of
// each test release, so that it publishes the settings in the format of that release.
//
//	change CONNECTION FOLDER site CODE            adds a site, and prints its number
//	change CONNECTION FOLDER routers SETTINGS     adds the routers of a settings file, at the site T01
package main

import (
	"context"
	"fmt"
	"os"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/audit"
	"github.com/robert-patrick-texas/flo/internal/auth"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/settings"
)

func main() {
	if len(os.Args) != 5 {
		fmt.Fprintln(os.Stderr, "change CONNECTION FOLDER site|routers VALUE")
		os.Exit(2)
	}
	if err := run(context.Background(), os.Args[1], os.Args[2], os.Args[3], os.Args[4]); err != nil {
		fmt.Fprintln(os.Stderr, "change:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, connection, folder, what, value string) error {
	db, err := settings.Open(ctx, connection, "flo test")
	if err != nil {
		return err
	}
	defer db.Close()
	s, who := settings.New(db, settings.Options{Directory: folder}), audit.Actor{Viewer: auth.Root}
	site := func(code string) (int64, error) {
		made, _, err := s.Sites.Create(ctx, who, apitypes.SiteInput{Code: code, Name: "Example " + code, Kind: "field", Enabled: true}, false)
		if err != nil {
			return 0, err
		}
		return made.Id, nil
	}
	if what == "site" {
		id, err := site(value)
		if err == nil {
			fmt.Println(id)
		}
		return err
	}
	from, err := model.ReadSettings(value)
	if err != nil {
		return err
	}
	at, err := site("T01")
	if err != nil {
		return err
	}
	for _, r := range from.Routers {
		if _, _, err := s.Routers.Create(ctx, who, apitypes.RouterInput{Name: r.Name, Address: r.Address.String(), SiteId: at, InterfacesFrom: "router", Enabled: true}, false); err != nil {
			return err
		}
	}
	return nil
}
