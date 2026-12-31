package cli

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
)

// TestASavedServerSaysWhenFloCountsAgain: flo-api knows whether the stored days are counted again. A new note is no reason for it.
func TestASavedServerSaysWhenFloCountsAgain(t *testing.T) {
	for _, counting := range []bool{false, true} {
		saved := routes{"PUT /enterprise-servers/101": func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			if err := json.NewEncoder(w).Encode(apitypes.EnterpriseServer{Id: 101, Name: "Payroll", Slug: "payroll", Counting: counting}); err != nil {
				t.Error(err)
			}
		}}
		out, errOut, code := runOver(t, saved, "", "", "servers", "change", "payroll", "--note", "Example")
		if code != ExitOK || strings.Contains(out, "again") != counting {
			t.Errorf("counting %v: it ended with %d and says\n%s%s", counting, code, out, errOut)
		}
	}
}
