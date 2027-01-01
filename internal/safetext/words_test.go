package safetext

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// The most words of a sentence that a person reads. web/src/lib/help/words.test.ts holds the pages to the same number.
const mostWords = 20

// TestSentencesAreShort reads the texts in the code: errors, notes in answers, and the help of the commands.
func TestSentencesAreShort(t *testing.T) {
	seen := 0
	for _, dir := range []string{"../../internal", "../../cmd"} {
		err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") || strings.HasSuffix(path, ".gen.go") {
				return err
			}
			seen += lookAt(t, path)
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if seen < 2000 {
		t.Errorf("only %d texts found: the test looks in the wrong place", seen)
	}
}

func lookAt(t *testing.T, path string) (seen int) {
	files := token.NewFileSet()
	file, err := parser.ParseFile(files, path, nil, parser.SkipObjectResolution)
	if err != nil {
		t.Fatal(err)
	}
	ast.Inspect(file, func(n ast.Node) bool {
		if _, ok := n.(*ast.Field); ok {
			return false // a tag of a struct is no text
		}
		e, ok := n.(ast.Expr)
		if !ok {
			return true
		}
		text, ok := textOf(e)
		if !ok {
			return true
		}
		if prose.MatchString(text) && !sql.MatchString(text) {
			seen++
			for _, s := range sentences(text) {
				if words := strings.Fields(s); len(words) > mostWords {
					t.Errorf("%s: %d words, %d at most. Make two sentences of it: %s", files.Position(e.Pos()), len(words), mostWords, s)
				}
			}
		}
		return false
	})
	return seen
}

var (
	prose = regexp.MustCompile(`[a-z,] [a-z]+ [a-z]`)
	sql   = regexp.MustCompile(`\b(SELECT|FROM|WHERE|INSERT|UPDATE|DELETE|CREATE|ALTER|DROP|SETTINGS|GROUP BY|ORDER BY|PARTITION|INTERVAL|JOIN)\b`)
	// A sentence ends at a mark before a capital letter, the word flo or a command between backticks. It also ends with its line.
	end   = regexp.MustCompile(`[.!?:]["')]*\s+(["'(]?[A-Z]|flo\b|\x60)|\n`)
	verbs = regexp.MustCompile(`%[-+# 0-9.\[\]*]*[a-zA-Z]`)
)

func sentences(text string) (out []string) {
	text = verbs.ReplaceAllString(text, "X")
	for {
		at := end.FindStringIndex(text)
		if at == nil {
			return append(out, text)
		}
		out, text = append(out, text[:at[0]+1]), text[at[0]+1:]
	}
}

// textOf is a text as it stands in the code. What is put into it at run time counts as one word.
func textOf(e ast.Expr) (string, bool) {
	switch e := e.(type) {
	case *ast.BasicLit:
		if e.Kind != token.STRING {
			return "", false
		}
		s, err := strconv.Unquote(e.Value)
		return s, err == nil
	case *ast.BinaryExpr:
		if e.Op != token.ADD {
			return "", false
		}
		left, l := textOf(e.X)
		right, r := textOf(e.Y)
		if !l && !r {
			return "", false
		}
		if !l {
			left = "X"
		}
		if !r {
			right = "X"
		}
		return left + right, true
	}
	return "", false
}

func TestSentences(t *testing.T) {
	got := sentences("It failed at %s: %w. Look at 1.5 files, e.g. this one. Then \"try\" again. flo waits:\nflo status")
	want := []string{"It failed at X:", " X.", " Look at 1.5 files, e.g. this one.", " Then \"try\" again.", " flo waits:", "\n", "flo status"}
	if !slices.Equal(got, want) {
		t.Errorf("got %q", got)
	}
}
