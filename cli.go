package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"strings"
)

// cliSchema versions the JSON every command writes, so the skill can tell a
// field it knows from one a newer version added.
const cliSchema = "transreader.cli/1"

// cliError is a failure with a code a script can branch on, rather than a
// message it has to parse.
type cliError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Hint    string `json:"hint,omitempty"`
}

func (e *cliError) Error() string { return e.Message }

func cliErrorf(code, format string, args ...any) *cliError {
	return &cliError{Code: code, Message: fmt.Sprintf(format, args...)}
}

func cliErrorHint(code, message, hint string) *cliError {
	return &cliError{Code: code, Message: message, Hint: hint}
}

// cliEnvelope is the one object a command writes to stdout.
type cliEnvelope struct {
	Schema   string    `json:"schema"`
	OK       bool      `json:"ok"`
	Command  string    `json:"command"`
	Data     any       `json:"data,omitempty"`
	Error    *cliError `json:"error,omitempty"`
	Warnings []string  `json:"warnings,omitempty"`
}

// cliContext carries what a command writes, so tests can run a command
// without touching the real stdout.
type cliContext struct {
	stdout io.Writer
	stderr io.Writer
	pretty bool
}

// runCLI runs a subcommand when args name one. It returns false when the
// program was started without one, so main can show the window.
func runCLI(args []string) (handled bool, code int) {
	var c *cliContext
	if len(args) == 0 {
		return false, 0
	}
	first := args[0]
	// Finder passes -psn_... on older macOS versions; the app is not a CLI
	// invocation then.
	if strings.HasPrefix(first, "-psn_") {
		return false, 0
	}
	if strings.HasPrefix(first, "-") {
		if first == "--help" || first == "-h" || first == "help" {
			printCLIUsage(os.Stdout)
			return true, 0
		}
		if first == "--version" || first == "-v" || first == "version" {
			c = &cliContext{stdout: os.Stdout, stderr: os.Stderr}
			return true, c.respond("version", cliVersionData(), nil, nil)
		}
		return false, 0
	}

	c = &cliContext{stdout: os.Stdout, stderr: os.Stderr}
	// The window's log goes to a file; a command's must not reach stdout, where
	// it would break the JSON.
	log.SetOutput(os.Stderr)

	cmd, rest := first, args[1:]
	switch cmd {
	case "doctor":
		return true, c.run("doctor", cmdDoctor, rest)
	case "setup":
		return true, c.run("setup", cmdSetup, rest)
	case "translate":
		return true, c.run("translate", cmdTranslate, rest)
	case "word":
		return true, c.run("word", cmdWord, rest)
	case "vocab":
		return true, c.run("vocab", cmdVocab, rest)
	case "history":
		return true, c.run("history", cmdHistory, rest)
	case "learn":
		return true, c.run("learn", cmdLearn, rest)
	case "skill":
		return true, c.run("skill", cmdSkill, rest)
	case "version":
		return true, c.respond("version", cliVersionData(), nil, nil)
	case "help":
		printCLIUsage(os.Stdout)
		return true, 0
	default:
		return true, c.respond(cmd, nil, nil, cliErrorHint("usage",
			"未知命令："+cmd, "运行 transreader --help 查看命令列表"))
	}
}

// commandFunc is one command. It returns the data for the envelope, warnings
// for the reader, and an error when it failed.
type commandFunc func(*cliContext, []string) (any, []string, error)

func (c *cliContext) run(name string, fn commandFunc, args []string) int {
	data, warnings, err := fn(c, args)
	return c.respond(name, data, warnings, err)
}

// runNested dispatches history/learn/skill/vocab to their subcommand. A bare
// command prints its own usage rather than guessing.
func (c *cliContext) runNested(name string, table map[string]commandFunc, args []string) int {
	if len(args) == 0 {
		return c.respond(name, nil, nil, cliErrorHint("usage",
			"缺少子命令", "可用："+strings.Join(sortedKeys(table), ", ")))
	}
	sub, rest := args[0], args[1:]
	fn, ok := table[sub]
	if !ok {
		return c.respond(name+" "+sub, nil, nil, cliErrorHint("usage",
			"未知子命令："+sub, "可用："+strings.Join(sortedKeys(table), ", ")))
	}
	data, warnings, err := fn(c, rest)
	return c.respond(name+" "+sub, data, warnings, err)
}

// respond writes the envelope and maps the error to an exit code.
func (c *cliContext) respond(command string, data any, warnings []string, err error) int {
	env := cliEnvelope{Schema: cliSchema, OK: err == nil, Command: command, Data: data, Warnings: warnings}
	if err != nil {
		var ce *cliError
		if !errors.As(err, &ce) {
			ce = &cliError{Code: "runtime", Message: err.Error()}
		}
		env.OK = false
		env.Data = nil
		env.Error = ce
	}
	enc := json.NewEncoder(c.stdout)
	enc.SetEscapeHTML(false)
	if c.pretty {
		enc.SetIndent("", "  ")
	}
	if encodeErr := enc.Encode(env); encodeErr != nil {
		fmt.Fprintln(c.stderr, "transreader:", encodeErr)
		return 1
	}
	if err == nil {
		return 0
	}
	return exitCodeFor(env.Error.Code)
}

func exitCodeFor(code string) int {
	switch code {
	case "usage", "not_a_word":
		return 2
	case "config", "no_api_key":
		return 3
	case "network", "provider", "timeout":
		return 4
	case "not_found":
		return 5
	case "db", "db_locked", "corrupt":
		return 6
	case "skill_exists":
		return 7
	default:
		return 1
	}
}

// flagSet makes a FlagSet that writes to stderr and accepts --pretty.
func (c *cliContext) flagSet(name string) *flag.FlagSet {
	fs := flag.NewFlagSet("transreader "+name, flag.ContinueOnError)
	fs.SetOutput(c.stderr)
	fs.BoolVar(&c.pretty, "pretty", false, "indent the JSON output")
	// JSON is the default; the flag stays for scripts that spell it out.
	_ = fs.Bool("json", true, "write JSON (the default)")
	return fs
}

func (c *cliContext) parse(fs *flag.FlagSet, args []string) error {
	if err := fs.Parse(reorderArgs(fs, args)); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return cliErrorHint("usage", "已显示帮助", "")
		}
		return cliErrorHint("usage", err.Error(), "")
	}
	return nil
}

// reorderArgs puts flags before positional arguments, so the documented forms
// ("translate TEXT --compact", "vocab add WORD --zh ...") parse even though
// the standard flag package stops at the first positional argument.
func reorderArgs(fs *flag.FlagSet, args []string) []string {
	var flags, positional []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			positional = append(positional, args[i+1:]...)
			break
		}
		if a == "-" || !strings.HasPrefix(a, "-") {
			positional = append(positional, a)
			continue
		}
		flags = append(flags, a)
		name := strings.TrimLeft(a, "-")
		if eq := strings.IndexByte(name, '='); eq >= 0 {
			name = name[:eq]
		}
		if name == "" {
			continue
		}
		f := fs.Lookup(name)
		if f == nil {
			continue
		}
		if bf, ok := f.Value.(interface{ IsBoolFlag() bool }); !ok || !bf.IsBoolFlag() {
			if i+1 < len(args) && !strings.Contains(a, "=") {
				flags = append(flags, args[i+1])
				i++
			}
		}
	}
	return append(flags, positional...)
}

func printCLIUsage(w io.Writer) {
	fmt.Fprint(w, `TransReader 命令行：翻译、查词、历史与学习记录，全部输出 JSON。

用法:
  transreader <命令> [参数]

命令:
  translate    翻译句子或段落并做语法分析
  word         查单词
  vocab        读写词库
  history      读取历史句子、单词、追问、写作纠错与统计摘要
  learn        写入/读取诊断、讲解、练习与复习进度
  skill        安装和管理自带的 transreader-coach skill
  setup        安装 transreader 命令入口和 skill
  doctor       检查配置、数据库、命令入口与 skill 状态
  version      显示版本

示例:
  transreader translate "The study shows that attention works."
  transreader word ubiquitous
  transreader history digest --days 30
  transreader learn due
  transreader skill install

每个命令都支持 --pretty；失败时输出 {ok:false,error:{code,message,hint}}。
`)
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	for i := 0; i < len(keys); i++ {
		for j := i + 1; j < len(keys); j++ {
			if keys[j] < keys[i] {
				keys[i], keys[j] = keys[j], keys[i]
			}
		}
	}
	return keys
}
