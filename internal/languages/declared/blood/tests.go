package blood

import (
	"encoding/json"
	"regexp"
	"strconv"
	"strings"

	idetesting "github.com/Andrea-Cavallo/adOmnia/internal/ide/testing"
	"github.com/Andrea-Cavallo/adOmnia/internal/languages/declared"
)

// bloodParser reads `blood --json test`: one JSON object on one line, printed when the run ends.
type bloodParser struct{ results []declared.TestCase }

func newBloodParser() idetesting.EventParser { return &bloodParser{} }

// bloodSuite is the only suite: a test's full name (`shop.cart.adds one`) is also its rerun target,
// and namespaces cannot be told from dots inside the free-text part.
const bloodSuite = "blood"

// bloodAt is `(main.blood:17)` in a failed assertion and `--> main.blood:16:12` in a compile error.
var bloodAt = regexp.MustCompile(`(?:\(|--> )([^\s()]+\.blood):(\d+)`)

type bloodReport struct {
	OK      bool   `json:"ok"`
	Error   string `json:"error"`
	Message string `json:"message"`
	Choices []struct {
		Name        string `json:"name"`
		Refusal     string `json:"refusal"`
		Cached      bool   `json:"cached"`
		Observation *struct {
			Stop   string `json:"stop"`
			Detail string `json:"detail"`
			Stdout string `json:"stdout"`
			Stderr string `json:"stderr"`
		} `json:"observation"`
	} `json:"choices"`
	Exclusions []bloodNote `json:"exclusions"`
	Refusals   []bloodNote `json:"refusals"`
}

type bloodNote struct {
	Name string `json:"name"`
	Why  string `json:"why"`
}

func (p *bloodParser) Parse(line []byte) (idetesting.Event, bool) {
	var report bloodReport
	if json.Unmarshal(line, &report) != nil {
		return idetesting.Event{}, false
	}
	seen := map[string]bool{}
	add := func(name, outcome, output string) {
		if seen[name] {
			return
		}
		seen[name] = true
		result := declared.TestCase{Suite: bloodSuite, Name: name, Outcome: outcome}
		if output = strings.TrimSpace(output); output != "" {
			result.Output = output + "\n"
		}
		if match := bloodAt.FindStringSubmatch(output); match != nil && outcome == "fail" {
			line, _ := strconv.Atoi(match[2])
			result.Failure = &idetesting.TestLocation{File: match[1], Line: line}
		}
		p.results = append(p.results, result)
	}
	for _, choice := range report.Choices {
		switch seen := choice.Observation; {
		case choice.Refusal != "":
			add(choice.Name, "fail", choice.Refusal)
		case seen == nil && !choice.Cached:
			add(choice.Name, "skip", "")
		case seen == nil:
			add(choice.Name, "pass", "")
		case report.OK || seen.Stop == "Complete":
			add(choice.Name, "pass", seen.Stdout+seen.Stderr)
		default:
			add(choice.Name, "fail", seen.Detail+seen.Stdout+seen.Stderr)
		}
	}
	for _, note := range report.Exclusions {
		add(note.Name, "skip", note.Why)
	}
	// A project that does not load has no choices: its error is a refusal, or a bare message.
	for _, note := range report.Refusals {
		add(note.Name, "fail", note.Why)
	}
	if report.Error != "" {
		add(report.Error, "fail", report.Message)
	}
	return idetesting.Event{}, false
}

func (p *bloodParser) Finish() []idetesting.Event { return declared.CaseEvents(p.results) }

// rerunBlood passes the full test name as the target; the tree shows "/" as "∕".
func rerunBlood(name string, args []string) []string {
	return append(append([]string{}, args...), strings.ReplaceAll(name, "∕", "/"))
}
