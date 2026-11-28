package cli

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/SaumoPal97/flagferry/internal/model"
)

func TestGridCellsSummariseAFlagInAFewWords(t *testing.T) {
	for want, flag := range map[string]*model.Flag{
		"?":     nil,
		"OFF":   {},
		"ON":    {Default: model.State{Enabled: true, Value: model.StringValue("")}},
		"ON 50": {Default: model.State{Enabled: true, Value: model.IntValue(50)}},
		`OFF "control" A/B +2 seg`: {
			Default:   model.State{Value: model.StringValue("control"), Variants: []model.Variant{{Key: "a"}}},
			Overrides: []model.Override{{Segment: "x"}, {Segment: "y"}},
		},
		`OFF "a very long valu…`: {Default: model.State{Value: model.StringValue("a very long value indeed")}},
	} {
		// Given / When
		got := cell(flag)

		// Then
		if got != want {
			t.Errorf("cell() = %q, want %q", got, want)
		}
	}
}

func TestDriftCountsReadAsEnglish(t *testing.T) {
	// Given / When
	one, several := differ(1), differ(3)

	// Then
	if one != "1 flag differs" || several != "3 flags differ" {
		t.Errorf("differ(1) = %q, differ(3) = %q", one, several)
	}
}

func TestMissingAPIKeyIsExplained(t *testing.T) {
	// Given
	t.Setenv("FLAGSMITH_API_KEY", "")
	var out, errOut bytes.Buffer

	// When
	code := Execute(context.Background(), []string{"diff"}, &out, &errOut)

	// Then
	if code != ExitError || !strings.Contains(errOut.String(), "missing Flagsmith Admin API key (set FLAGSMITH_API_KEY or pass --api-key)") {
		t.Fatalf("code=%d stderr=%q", code, errOut.String())
	}
}

func TestHelpNeverPrintsTheAPIKey(t *testing.T) {
	// Given
	t.Setenv("FLAGSMITH_API_KEY", "super-secret-key")
	var out, errOut bytes.Buffer

	// When
	Execute(context.Background(), []string{"--help"}, &out, &errOut)
	Execute(context.Background(), []string{"promote", "--help"}, &out, &errOut)

	// Then
	if strings.Contains(out.String()+errOut.String(), "super-secret-key") {
		t.Fatal("help output leaked FLAGSMITH_API_KEY")
	}
}

func TestWithoutATerminalTheBareCommandPrintsHelp(t *testing.T) {
	// Given
	var out, errOut bytes.Buffer

	// When
	code := Execute(context.Background(), nil, &out, &errOut)

	// Then
	if code != ExitOK || !strings.Contains(out.String(), "Run without a command to open the interactive view.") {
		t.Errorf("code=%d stdout=%q", code, out.String())
	}
}
