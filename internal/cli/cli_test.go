package cli

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/SaumoPal97/flagferry/internal/flagsmith"
	"github.com/SaumoPal97/flagferry/internal/model"
	"github.com/SaumoPal97/flagferry/internal/promote"
	"github.com/SaumoPal97/flagferry/internal/workspace"
)

func TestCell(t *testing.T) {
	cases := []struct {
		flag *model.Flag
		want string
	}{
		{nil, "?"},
		{&model.Flag{}, "OFF"},
		{&model.Flag{Default: model.State{Enabled: true, Value: model.StringValue("")}}, "ON"},
		{&model.Flag{Default: model.State{Enabled: true, Value: model.IntValue(50)}}, "ON 50"},
		{&model.Flag{
			Default:   model.State{Value: model.StringValue("control"), Variants: []model.Variant{{Key: "a"}}},
			Overrides: []model.Override{{Segment: "x"}, {Segment: "y"}},
		}, `OFF "control" A/B +2 seg`},
		{&model.Flag{Default: model.State{Value: model.StringValue("a very long value indeed")}}, `OFF "a very long valu…`},
	}
	for _, c := range cases {
		if got := cell(c.flag); got != c.want {
			t.Errorf("cell() = %q, want %q", got, c.want)
		}
	}
}

func TestSlugAndGrammar(t *testing.T) {
	if got := promote.Slug(" Demo Shop / Prod "); got != "demo-shop---prod" {
		t.Errorf("slug = %q", got)
	}
	if differ(1) != "1 flag differs" || differ(3) != "3 flags differ" {
		t.Error("differ grammar")
	}
}

func TestPickSourceDefaultsToPreviousEnv(t *testing.T) {
	envs := []flagsmith.Environment{{ID: 1, Name: "Development", APIKey: "d"}, {ID: 2, Name: "Staging", APIKey: "s"}, {ID: 3, Name: "Production", APIKey: "p"}}
	w := workspace.New(nil, workspace.NewCatalog(flagsmith.Project{Name: "P"}, nil, nil), envs)
	src, err := pickSource(w, "", envs[2])
	if err != nil || src.Name != "Staging" {
		t.Fatalf("got %v, %v", src.Name, err)
	}
	if _, err := pickSource(w, "", envs[0]); err == nil {
		t.Error("first environment has no previous one")
	}
	if src, _ := pickSource(w, "development", envs[2]); src.Name != "Development" {
		t.Errorf("explicit --from ignored: %v", src.Name)
	}
}

func TestUsageErrorsExitTwo(t *testing.T) {
	t.Setenv("FLAGSMITH_API_KEY", "")
	var out, errOut bytes.Buffer
	code := Execute(context.Background(), []string{"promote", "x"}, &out, &errOut)
	if code != ExitError || !strings.Contains(errOut.String(), "--to is required") {
		t.Fatalf("code=%d stderr=%q", code, errOut.String())
	}
	code = Execute(context.Background(), []string{"diff"}, &out, &errOut)
	if code != ExitError || !strings.Contains(errOut.String(), "FLAGSMITH_API_KEY") {
		t.Fatalf("code=%d stderr=%q", code, errOut.String())
	}
}

func TestHelpNeverPrintsTheAPIKey(t *testing.T) {
	t.Setenv("FLAGSMITH_API_KEY", "super-secret-key")
	var out, errOut bytes.Buffer
	Execute(context.Background(), []string{"--help"}, &out, &errOut)
	Execute(context.Background(), []string{"promote", "--help"}, &out, &errOut)
	if strings.Contains(out.String()+errOut.String(), "super-secret-key") {
		t.Fatal("help output leaked FLAGSMITH_API_KEY")
	}
}
