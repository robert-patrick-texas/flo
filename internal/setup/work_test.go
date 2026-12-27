package setup

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/ClickHouse/ch-go"
	"github.com/ClickHouse/ch-go/chpool"
	"github.com/ClickHouse/ch-go/proto"

	"github.com/robert-patrick-texas/flo/internal/config"
	"github.com/robert-patrick-texas/flo/internal/model"
	"github.com/robert-patrick-texas/flo/internal/testdb"
)

// Work makes the tables and the first admin, once. After an older copy came back, it raises the numbers and publishes the
// settings with a version that the collector takes.
func TestWork(t *testing.T) {
	pg, flows := testdb.EmptyPostgres(t), testdb.ClickHouse(t)
	dir := t.TempDir()
	var settingsName string
	if err := pg.QueryRow(t.Context(), "SELECT current_database()").Scan(&settingsName); err != nil {
		t.Fatal(err)
	}
	host := pg.Config().ConnConfig.Host
	text := fmt.Sprintf("[settings]\ndirectory = %q\n[postgres]\nconnection = \"host=%s dbname=%s\"\n[clickhouse]\naddress = %q\nuser = \"default\"\npassword_file = \"\"\ndatabase = %q\n",
		dir, host, settingsName, os.Getenv("FLO_TEST_CLICKHOUSE"), nameOf(t, flows))
	if err := os.WriteFile(filepath.Join(dir, "config.toml"), []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := config.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	r, err := Work(t.Context(), c, Task{})
	if err != nil || len(r.Files) == 0 || r.Admins != 0 {
		t.Fatalf("the first run gives %+v, %v", r, err)
	}
	if _, err := Work(t.Context(), c, Task{Admin: &Admin{"jsmith", "Jo Smith", "short"}}); err == nil {
		t.Error("a short password was taken")
	}
	for range 2 {
		r, err = Work(t.Context(), c, Task{Admin: &Admin{"jsmith", "Jo Smith", "correct horse battery"}})
		if err != nil || r.Admins != 1 || len(r.Files) != 0 {
			t.Fatalf("the admin gives %+v, %v", r, err)
		}
	}
	file := filepath.Join(dir, model.SettingsFile)
	s, err := model.ReadSettings(file)
	if err != nil {
		t.Fatal(err)
	}
	s.Version, s.Sites = 40, []model.Site{{ID: 777, Code: "S77", Name: "Newer than the copy", Kind: model.FieldSite}}
	if err := model.WriteSettings(file, s); err != nil {
		t.Fatal(err)
	}
	if _, err := Work(t.Context(), c, Task{Raise: true}); err != nil {
		t.Fatal(err)
	}
	var id int
	if err := pg.QueryRow(t.Context(), "INSERT INTO site (code, name) VALUES ('S78', 'New') RETURNING id").Scan(&id); err != nil || id <= 777 {
		t.Errorf("a new site gets the number %d (%v), and a flow may have 777", id, err)
	}
	if s, err = model.ReadSettings(file); err != nil || s.Version <= 40 || len(s.Sites) != 0 {
		t.Errorf("the published settings are version %d with %d sites (%v): the collector takes only a version above 40", s.Version, len(s.Sites), err)
	}
}

// The numbers go up in the copy, before it takes the place of the settings database. Nothing is published yet.
func TestTheNumbersOfTheCopy(t *testing.T) {
	pg, flows := testdb.EmptyPostgres(t), testdb.ClickHouse(t)
	dir := t.TempDir()
	server := pg.Config().ConnConfig
	text := fmt.Sprintf("[settings]\ndirectory = %q\n[postgres]\nconnection = \"host=%s dbname=%s\"\n[clickhouse]\naddress = %q\nuser = \"default\"\npassword_file = \"\"\ndatabase = %q\n",
		dir, server.Host, "flo_nowhere", os.Getenv("FLO_TEST_CLICKHOUSE"), nameOf(t, flows))
	if err := os.WriteFile(filepath.Join(dir, "config.toml"), []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := config.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := flows.Do(t.Context(), ch.Query{Body: "INSERT INTO site_pair_1h (time, src_site, bytes, flows) VALUES (toStartOfHour(now()), 900, 1, 1)"}); err != nil {
		t.Fatal(err)
	}
	if _, err := Work(t.Context(), c, Task{Raise: true, Copy: server.Database}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, model.SettingsFile)); err == nil {
		t.Error("the settings of the copy were published before it is in force")
	}
	var id int
	if err := pg.QueryRow(t.Context(), "INSERT INTO site (code, name) VALUES ('S78', 'New') RETURNING id").Scan(&id); err != nil || id != 901 {
		t.Errorf("a new site in the copy gets the number %d (%v), and stored flows have 900", id, err)
	}
}

func nameOf(t *testing.T, flows *chpool.Pool) string {
	t.Helper()
	var name proto.ColStr
	if err := flows.Do(t.Context(), ch.Query{Body: "SELECT currentDatabase() AS n", Result: proto.Results{{Name: "n", Data: &name}}}); err != nil {
		t.Fatal(err)
	}
	return name.Row(0)
}
