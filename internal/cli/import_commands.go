package cli

import (
	"fmt"
	"net/http"
	"net/url"
	"path/filepath"
	"slices"
	"strconv"
	"unicode/utf8"

	"github.com/spf13/cobra"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/format"
	"github.com/robert-patrick-texas/flo/internal/model"
)

func init() { register(groupDefine, newImport) }

// importKinds are what flo import takes. A kind with file reads one, and a kind with source asks another system.
var importKinds = []struct {
	name, about  string
	file, source bool
}{
	{"sites", "Sites with their regions and coordinates", true, false},
	{"routers", "Routers and the addresses that they send from", true, false},
	{"interfaces", "Interfaces and their roles", true, false},
	{"circuits", "Circuits and their rates", true, false},
	{"ranges", "Address ranges", true, false},
	{"organizations", "Organizations", true, false},
	{"labels", "Labels and their ranges", true, false},
	{"servers", "Servers with their addresses and ports", true, false},
	{"connections", "VPNs and partners with their tunnels", true, false},
	{"published-servers", "The addresses that servers have outside the firewall", true, false},
	{"hosts", "Names of hosts", true, false},
	{"hirdir", "The exchange file of hirdir, or hirdir itself", true, true},
	{"palo-alto", "What flo firewall extract wrote", true, false},
	{"infoblox", "Networks of Infoblox", false, true},
	{"vakr", "Interfaces of vakr", false, true},
	{"provider", "The address lists of providers", false, true},
	{"as-data", "AS numbers and their names", false, true},
}

// maxImport is the largest file that the API takes.
const maxImport = 32 << 20

func newImport(a *App) *cobra.Command {
	c := &cobra.Command{
		Use:   "import",
		Short: "Import sites, routers, ranges and more",
		Long: "Import a CSV file, or read another system now.\n\nFor a file, flo first shows what would change, and then asks. One mistake stops the whole file. " +
			"A file adds and changes. It removes what it does not name only with --replace.\n" +
			"For another system, flo asks nothing: it applies a usual change, and a large one waits for flo import apply. To look first, give --plan.",
	}
	for _, k := range importKinds {
		c.AddCommand(importKind(a, k.name, k.about, k.file, k.source))
	}
	c.AddCommand(importHistory(a), importShow(a), importApply(a), importRollback(a), importSources(a), importDownload(a))
	return c
}

// importing holds the options of one import.
type importing struct {
	plan, yes, replace, edits bool
	source                    string
}

func importKind(a *App, kind, about string, file, source bool) *cobra.Command {
	var o importing
	c := &cobra.Command{Use: kind + " FILE", Short: about, Args: cobra.ExactArgs(1), Example: "  flo import " + kind + " " + kind + ".csv --plan\n  flo import " + kind + " " + kind + ".csv"}
	switch {
	case file && source:
		c.Use, c.Args, c.Example = kind+" [FILE]", cobra.MaximumNArgs(1), "  flo import "+kind+" FILE --plan\n  flo import "+kind
	case source:
		c.Use, c.Args, c.Example = kind, cobra.NoArgs, "  flo import "+kind+" --plan\n  flo import "+kind
	}
	f := c.Flags()
	f.BoolVar(&o.plan, "plan", false, "only show what would change")
	if file {
		yesFlag(c, &o.yes)
		f.BoolVar(&o.replace, "replace", false, "remove what the file does not name")
		f.BoolVar(&o.edits, "replace-edits", false, "also replace what somebody changed in flo")
	}
	if source {
		c.Long = about + ".\n\n" + map[bool]string{true: "Without a file, flo asks", false: "It takes no file: flo asks"}[file] + " the source now, and applies a usual change by itself. A large one waits for flo import apply."
		f.StringVar(&o.source, "source", "", "`name` of the source, when there are several of this kind")
	}
	c.RunE = func(c *cobra.Command, args []string) error {
		if len(args) == 0 {
			if o.yes || o.replace || o.edits {
				return usage("--yes, --replace and --replace-edits are for a file")
			}
			return a.runSource(c, kind, o)
		}
		if o.source != "" {
			return usage("give a file or --source, and not both")
		}
		return a.importFile(c, kind, args[0], o)
	}
	return c
}

func (a *App) importFile(c *cobra.Command, kind, file string, o importing) error {
	if err := a.canAsk(o.yes || o.plan, "--plan or "); err != nil {
		return err
	}
	text, err := readImport(file)
	if err != nil {
		return err
	}
	if _, err := a.zone(c.Context()); err != nil {
		return err
	}
	x, err := do[apitypes.Import](c.Context(), a, http.MethodPost, "/imports", apitypes.ImportInput{Kind: apitypes.ImportInputKind(kind), Name: filepath.Base(file), Content: text, Replace: o.replace})
	if err != nil {
		return err
	}
	if x, err = a.checked(c, x); err != nil {
		return err
	}
	p := x.Plan
	if x.State == apitypes.ImportStatePlanned && !hasPlan(x) {
		return fmt.Errorf("flo-api did not say what import %d changes, so it is not applied. To look again: flo import show %d", x.Id, x.Id)
	}
	stop := o.plan || x.State != apitypes.ImportStatePlanned || p.Added+p.Changed+p.Removed == 0 && !(o.edits && len(p.Questions) > 0)
	if a.people() || stop {
		if err := a.Print(x, planTable(x, stop)); err != nil {
			return err
		}
	}
	switch {
	case x.State == apitypes.ImportStateRefused:
		return fmt.Errorf("nothing of %s is taken: correct %s and import it again", file, format.Plural(int64(len(p.Mistakes)), "mistake"))
	case x.State != apitypes.ImportStatePlanned:
		return fmt.Errorf("import %d is %s, and not planned", x.Id, x.State)
	case stop:
		return nil
	case x.NeedsApproval != "" && o.yes: // --yes stands for the usual question, and not for this one
		return fmt.Errorf("this import needs a look by a person. %s To apply it: flo import apply %d", x.NeedsApproval, x.Id)
	}
	if a.people() {
		fmt.Fprintln(a.Err)
	}
	if err := a.agree(c.Context(), o.yes, fmt.Sprintf("Apply import %d?", x.Id)); err != nil {
		return fmt.Errorf("%w. The plan stays: flo import apply %d", err, x.Id)
	}
	return a.applyImport(c, x.Id, o.edits)
}

func readImport(file string) (string, error) {
	text, err := readAtMost(file, maxImport)
	switch {
	case err != nil:
		return "", err
	case len(text) > maxImport:
		return "", fmt.Errorf("%s is larger than 32 MB: cut it into parts", file)
	case !utf8.Valid(text):
		return "", fmt.Errorf("%s is not UTF-8: save it again as \"CSV UTF-8\"", file)
	}
	return string(text), nil
}

// checked waits until flo-worker has read the file.
func (a *App) checked(c *cobra.Command, x apitypes.Import) (apitypes.Import, error) {
	if x.State != apitypes.ImportStateChecking {
		return x, nil
	}
	w := work{fmt.Sprintf("import %d", x.Id), importPath(x.Id), fmt.Sprintf("Nothing is changed yet. To see it: flo import show %d", x.Id)}
	return await(c.Context(), a, w, func(x apitypes.Import) step {
		if x.State == apitypes.ImportStateChecking {
			return waiting
		}
		return ended
	})
}

func importPath(id int64) string { return "/imports/" + strconv.FormatInt(id, 10) }

func (a *App) applyImport(c *cobra.Command, id int64, edits bool) error {
	x, err := do[apitypes.Import](c.Context(), a, http.MethodPost, importPath(id)+"/apply", apitypes.ImportChoice{ReplaceEdits: edits})
	if err != nil {
		return err
	}
	if x.State != apitypes.ImportStateApplied {
		return fmt.Errorf("import %d is %s, and not applied. To look at it: flo import show %d", id, x.State, id)
	}
	t := importRows([]apitypes.Import{x}, a.tz)
	if hasPlan(x) {
		t.Notes = append(t.Notes, counts(x))
	}
	if x.SettingsVersion > 0 {
		t.Notes = append(t.Notes, "It is applied. To take it back: flo import rollback "+strconv.FormatInt(id, 10))
	} else { // names of hosts, published servers and AS data are not in a version of the settings
		t.Notes = append(t.Notes, "It is applied. flo cannot take it back.")
	}
	return a.Print(x, t)
}

// sourceRun is what one run of a source did. It can make several imports: vakr gives interfaces, and new pairs of routers.
type sourceRun struct {
	Job     apitypes.Job      `json:"job"`
	Imports []apitypes.Import `json:"imports"`
}

// runSource has flo-worker read another system now. What it changes, or would change, is in imports of their own.
func (a *App) runSource(c *cobra.Command, kind string, o importing) error {
	all, err := do[apitypes.SourceList](c.Context(), a, http.MethodGet, "/sources", nil)
	if err != nil {
		return err
	}
	of := slices.DeleteFunc(all.Items, func(s apitypes.Source) bool { return s.Kind != kind || o.source != "" && s.Name != o.source })
	switch {
	case len(of) == 0:
		return usage("flo has no such source of the kind %s. flo import sources lists them. An admin adds one on the page Admin", kind)
	case len(of) > 1:
		return usage("there are %d sources of the kind %s: name one with --source", len(of), kind)
	}
	ref, err := do[apitypes.JobRef](c.Context(), a, http.MethodPost, "/sources/"+strconv.FormatInt(of[0].Id, 10)+"/run?hold="+strconv.FormatBool(o.plan), nil)
	if err != nil {
		return err
	}
	job, err := a.job(c.Context(), ref.JobId)
	if err != nil {
		return err
	}
	found, err := pages[apitypes.Import](c.Context(), a, "/imports", nil, 50)
	if err != nil {
		return err
	}
	id := strconv.FormatInt(of[0].Id, 10)
	run := sourceRun{Job: job, Imports: []apitypes.Import{}}
	for _, x := range slices.Backward(found.Items) { // the newest is the first of the list
		if x.Source.Id != id || x.At.Before(job.CreatedAt) {
			continue
		}
		if x, err = a.checked(c, x); err != nil {
			return err
		}
		run.Imports = append(run.Imports, x)
	}
	if err := a.Print(run, runTable(of[0].Name, run)); err != nil {
		return err
	}
	for _, x := range run.Imports {
		if x.State == apitypes.ImportStateRefused {
			return fmt.Errorf("import %d of %s is not taken: %s", x.Id, of[0].Name, format.Plural(int64(len(x.Plan.Mistakes)), "mistake"))
		}
	}
	return nil
}

func importDownload(a *App) *cobra.Command {
	var kinds []string
	for _, k := range importKinds {
		if _, is := model.CSVColumns[k.name]; is && k.file {
			kinds = append(kinds, k.name)
		}
	}
	return &cobra.Command{
		Use:     "download KIND",
		Short:   "Write what flo has now as a CSV that it can import again",
		Example: "  flo import download interfaces > interfaces.csv",
		Args:    cobra.MatchAll(cobra.ExactArgs(1), cobra.OnlyValidArgs), ValidArgs: kinds,
		RunE: func(c *cobra.Command, args []string) error {
			api, err := a.API()
			if err != nil {
				return err
			}
			return api.Download(c.Context(), "/csv/"+url.PathEscape(args[0]), a.Out)
		},
	}
}

func importSources(a *App) *cobra.Command {
	return &cobra.Command{
		Use: "sources", Short: "List the systems that flo reads by itself", Example: "  flo import sources", Args: cobra.NoArgs,
		RunE: func(c *cobra.Command, _ []string) error {
			zone, err := a.zone(c.Context())
			if err != nil {
				return err
			}
			all, err := do[apitypes.SourceList](c.Context(), a, http.MethodGet, "/sources", nil)
			if err != nil {
				return err
			}
			at := showTime(zone)
			t := Table{Columns: []Column{{Name: "kind"}, {Name: "source"}, {Name: "address"}, {Name: "enabled", Show: showYesNo}, {Name: "every", Show: showMinutes},
				{Name: "last_run", Show: at}, {Name: "last_good", Show: at}, {Name: "objects", Show: showCount}, {Name: "error"}}}
			for _, s := range all.Items {
				t.Rows = append(t.Rows, []any{s.Kind, s.Name, s.Address, s.Enabled, s.EveryMinutes, moment(s.LastRunAt), moment(s.LastGoodAt), s.Objects, s.LastError})
			}
			return a.Print(all, t)
		},
	}
}
