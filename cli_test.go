package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"transreader-go/internal/apperr"
)

type testEnvelope struct {
	Schema   string          `json:"schema"`
	OK       bool            `json:"ok"`
	Command  string          `json:"command"`
	Data     json.RawMessage `json:"data"`
	Error    *apperr.Error   `json:"error"`
	Warnings []string        `json:"warnings"`
}

func testCLI(t *testing.T) (*cliContext, *bytes.Buffer, *bytes.Buffer) {
	t.Helper()
	var out, errOut bytes.Buffer
	return &cliContext{stdout: &out, stderr: &errOut}, &out, &errOut
}

func runCommand(t *testing.T, fn commandFunc, args ...string) (testEnvelope, int) {
	t.Helper()
	c, out, errOut := testCLI(t)
	code := c.run("test", fn, args)
	var env testEnvelope
	if err := json.Unmarshal(out.Bytes(), &env); err != nil {
		t.Fatalf("stdout is not one JSON object: %v\n%s\nstderr:%s", err, out.String(), errOut.String())
	}
	return env, code
}

func tempHistory(t *testing.T) *history {
	t.Helper()
	t.Setenv("TR_CONFIG_DIR", t.TempDir())
	store, err := openHistory()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.close() })
	return store
}

func TestCLIErrorEnvelopeMapsExitCode(t *testing.T) {
	c, out, _ := testCLI(t)
	code := c.respond("translate", nil, nil, apperr.WithHint("no_api_key", "没有 Key", "去设置"))
	if code != 3 {
		t.Fatalf("exit code = %d, want 3", code)
	}
	var env testEnvelope
	if err := json.Unmarshal(out.Bytes(), &env); err != nil {
		t.Fatal(err)
	}
	if env.OK || env.Error == nil || env.Error.Code != "no_api_key" {
		t.Fatalf("envelope = %+v", env)
	}
	if env.Schema != cliSchema {
		t.Fatalf("schema = %q", env.Schema)
	}
}

func TestTranslateReadsFileAndNeedsKey(t *testing.T) {
	t.Setenv("TR_CONFIG_DIR", t.TempDir())
	dir := t.TempDir()
	file := filepath.Join(dir, "in.txt")
	if err := os.WriteFile(file, []byte("The study shows."), 0o644); err != nil {
		t.Fatal(err)
	}
	env, code := runCommand(t, cmdTranslate, "-f", file)
	if env.OK || env.Error == nil || env.Error.Code != "no_api_key" {
		t.Fatalf("expected no_api_key, got ok=%v err=%+v code=%d", env.OK, env.Error, code)
	}
}

func TestDigestSeparatesExposureFromEvidence(t *testing.T) {
	store := tempHistory(t)
	now := time.Now()
	sentences := []Sentence{
		{
			EN: "The report, which was published, shows a trend.", ZH: "报告显示趋势。",
			Structure: "主谓宾（非限制性定语从句）", Tense: "一般现在时",
			Tip: "which 引导非限制性定语从句。",
			Explanations: []Explanation{
				{Selected: "which was published", Question: "为什么用 which？", At: "2026-12-01 10:00"},
			},
		},
	}
	if _, err := store.saveTranslation(now, sentences, "Safari", "", time.Second); err != nil {
		t.Fatal(err)
	}
	if err := store.saveWritingReview(now, "The list are here.", "The list is here.",
		[]writingNote{{Type: "主谓一致", From: "are", To: "is"}}, "Mail"); err != nil {
		t.Fatal(err)
	}
	d, err := store.buildDigest(now.AddDate(0, 0, -1), now.Add(time.Minute), 1)
	if err != nil {
		t.Fatal(err)
	}
	var relative *digestTag
	for i := range d.Tags {
		if d.Tags[i].Tag == "clause_relative" {
			relative = &d.Tags[i]
		}
	}
	if relative == nil {
		t.Fatalf("clause_relative missing: %+v", d.Tags)
	}
	if relative.Exposure != 1 || relative.AskedAbout != 1 {
		t.Errorf("relative = %+v, want exposure 1 and askedAbout 1", relative)
	}
	var agreement *digestTag
	for i := range d.Tags {
		if d.Tags[i].Tag == "subject_verb_agreement" {
			agreement = &d.Tags[i]
		}
	}
	if agreement == nil || agreement.WritingErrors != 1 {
		t.Fatalf("writing evidence missing: %+v", d.Tags)
	}
	if d.Totals.WritingReviews != 1 || d.Totals.Explanations != 1 {
		t.Errorf("totals = %+v", d.Totals)
	}
	if len(d.WritingErrors) != 1 || d.WritingErrors[0].Label != "主谓一致" {
		t.Errorf("writing errors = %+v", d.WritingErrors)
	}
}

func TestLearnSaveDueAnswer(t *testing.T) {
	store := tempHistory(t)
	now := time.Now()
	bundle := studyBundle{
		Kind:    "review",
		Summary: "test",
		WeakPoints: []bundleWeak{
			{Tag: "clause_relative", Severity: 4, Confidence: 0.7, Evidence: json.RawMessage(`{"sentenceIds":[]}`)},
		},
		Quizzes: []bundleQuiz{
			{Tag: "clause_relative", Type: "choice", Prompt: "p", Options: []string{"that", "which"}, Answer: "B", Difficulty: 2},
			{Tag: "clause_relative", Type: "translate", Prompt: "t", Answer: "a", Difficulty: 3},
		},
	}
	if err := store.validateStudy(bundle); err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(bundle)
	ids, err := store.saveStudy(bundle, raw, now)
	if err != nil {
		t.Fatal(err)
	}
	quizIDs := ids["quizIds"].([]int64)
	if len(quizIDs) != 2 {
		t.Fatalf("quiz ids = %v", ids)
	}
	due, err := store.dueQuizzes(now, 10)
	if err != nil || len(due) != 2 {
		t.Fatalf("due = %v, %v", due, err)
	}
	if due[0].Answer == "" {
		t.Fatal("the store keeps the answer, the command must hide it")
	}

	env, code := runCommand(t, cmdLearnDue)
	if code != 0 {
		t.Fatalf("due failed: %+v %s", env.Error, string(env.Data))
	}
	if strings.Contains(string(env.Data), `"answer"`) {
		t.Fatalf("learn due leaked the answer: %s", env.Data)
	}

	env, code = runCommand(t, cmdLearnAnswer, "1", "--answer", "B")
	if code != 0 || !env.OK {
		t.Fatalf("answer failed: %+v", env.Error)
	}
	var result map[string]any
	_ = json.Unmarshal(env.Data, &result)
	if result["correct"] != true {
		t.Fatalf("answer result = %v", result)
	}
	if result["intervalDays"].(float64) != 1 {
		t.Errorf("first correct interval = %v, want 1", result["intervalDays"])
	}

	env, code = runCommand(t, cmdLearnAnswer, "2", "--answer", "wrong", "--correct", "false", "--feedback", "nope")
	if code != 0 {
		t.Fatalf("graded answer failed: %+v", env.Error)
	}
	_ = json.Unmarshal(env.Data, &result)
	if result["correct"] != false {
		t.Fatalf("graded result = %v", result)
	}
}

func TestLearnAnswerRequiresGradeForOpenQuestions(t *testing.T) {
	store := tempHistory(t)
	now := time.Now()
	bundle := studyBundle{
		Kind: "quiz",
		Quizzes: []bundleQuiz{
			{Tag: "clause_relative", Type: "translate", Prompt: "t", Answer: "a"},
		},
	}
	raw, _ := json.Marshal(bundle)
	if _, err := store.saveStudy(bundle, raw, now); err != nil {
		t.Fatal(err)
	}
	env, code := runCommand(t, cmdLearnAnswer, "1", "--answer", "a")
	if code != 2 || env.Error == nil || env.Error.Code != "usage" {
		t.Fatalf("expected usage error, got %+v (code %d)", env.Error, code)
	}
}

func TestSkillInstallStatusUninstall(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	if err := os.MkdirAll(filepath.Join(home, ".claude"), 0o755); err != nil {
		t.Fatal(err)
	}
	result, err := installSkill(skillInstallOptions{Targets: []string{"auto"}})
	if err != nil {
		t.Fatal(err)
	}
	skillFile := filepath.Join(result.Canonical, "SKILL.md")
	if _, err := os.Stat(skillFile); err != nil {
		t.Fatalf("SKILL.md missing: %v", err)
	}
	link := filepath.Join(home, ".claude", "skills", skillName)
	if !sameFile(link, result.Canonical) {
		t.Fatalf("claude link missing: %s", link)
	}
	status := skillStatus()
	if !status.Installed || status.Version != embeddedSkillVersion() {
		t.Fatalf("status = %+v", status)
	}
	// An edited file must survive an uninstall without --force.
	if err := os.WriteFile(filepath.Join(result.Canonical, "SKILL.md"), []byte("edited"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := uninstallSkill(false); err == nil {
		t.Fatal("uninstall removed an edited skill without --force")
	}
	if _, err := uninstallSkill(true); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(result.Canonical); !os.IsNotExist(err) {
		t.Fatalf("canonical still exists: %v", err)
	}
}

func TestInstallShimLinksExecutable(t *testing.T) {
	dir := t.TempDir()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	link, err := installShim(dir, exe, false)
	if err != nil {
		t.Fatal(err)
	}
	if !sameFile(link, exe) {
		t.Fatalf("link %s does not point at %s", link, exe)
	}
	if _, err := installShim(dir, exe, false); err != nil {
		t.Fatalf("idempotent install failed: %v", err)
	}
}

func TestParseSince(t *testing.T) {
	now := time.Date(2026, 12, 4, 12, 0, 0, 0, time.Local)
	for _, tc := range []struct {
		in   string
		want time.Time
	}{
		{"7d", now.AddDate(0, 0, -7)},
		{"24h", now.Add(-24 * time.Hour)},
		{"2026-11-01", time.Date(2026, 11, 1, 0, 0, 0, 0, time.Local)},
	} {
		got, err := parseSince(tc.in, now)
		if err != nil || !got.Equal(tc.want) {
			t.Errorf("parseSince(%q) = %v, %v; want %v", tc.in, got, err, tc.want)
		}
	}
	if _, err := parseSince("soon", now); err == nil {
		t.Error("parseSince accepted nonsense")
	}
}

func TestLearnSaveNormalizesChineseTagLabels(t *testing.T) {
	store := tempHistory(t)
	bundle := studyBundle{
		Kind: "diagnosis",
		WeakPoints: []bundleWeak{
			{Tag: "定语从句", Severity: 3, Confidence: 0.6},
		},
		Quizzes: []bundleQuiz{
			{Tag: "定语从句", Type: "choice", Prompt: "p", Options: []string{"a", "b"}, Answer: "A"},
		},
	}
	if err := store.validateStudy(bundle); err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(bundle)
	if _, err := store.saveStudy(bundle, raw, time.Now()); err != nil {
		t.Fatal(err)
	}
	weak, err := store.weakPoints(10)
	if err != nil || len(weak) != 1 {
		t.Fatalf("weak = %v, %v", weak, err)
	}
	if weak[0].Tag != "clause_relative" || weak[0].Status != "active" {
		t.Fatalf("tag was not normalized: %+v", weak[0])
	}
}

func TestReorderArgsPutsFlagsFirst(t *testing.T) {
	fs := flag.NewFlagSet("test", flag.ContinueOnError)
	var compact bool
	var limit int
	fs.BoolVar(&compact, "compact", false, "")
	fs.IntVar(&limit, "limit", 5, "")
	if err := fs.Parse(reorderArgs(fs, []string{"text", "--compact", "--limit", "3"})); err != nil {
		t.Fatal(err)
	}
	if !compact || limit != 3 || fs.NArg() != 1 || fs.Arg(0) != "text" {
		t.Fatalf("compact=%v limit=%d args=%v", compact, limit, fs.Args())
	}
}

func TestTranslateFlagsAfterTextParse(t *testing.T) {
	t.Setenv("TR_CONFIG_DIR", t.TempDir())
	env, code := runCommand(t, cmdTranslate, "hello", "--compact")
	if env.Error == nil || env.Error.Code != "no_api_key" || code != 3 {
		t.Fatalf("expected no_api_key, got %+v code=%d", env.Error, code)
	}
}

func TestVocabFlagsAfterWord(t *testing.T) {
	t.Setenv("TR_CONFIG_DIR", t.TempDir())
	env, code := runCommand(t, cmdVocabAdd, "ubiquitous", "--zh", "无处不在的")
	if code != 0 || !env.OK {
		t.Fatalf("vocab add failed: %+v", env.Error)
	}
	env, code = runCommand(t, cmdVocabList)
	if code != 0 || !strings.Contains(string(env.Data), "ubiquitous") {
		t.Fatalf("vocab list = %s, %+v", env.Data, env.Error)
	}
}
