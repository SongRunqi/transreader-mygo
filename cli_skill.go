package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"time"

	"transreader-go/internal/apperr"
)

var skillCommands = map[string]commandFunc{
	"install":   cmdSkillInstall,
	"status":    cmdSkillStatus,
	"uninstall": cmdSkillUninstall,
	"print":     cmdSkillPrint,
	"check":     cmdSkillCheck,
	"update":    cmdSkillUpdate,
	"rollback":  cmdSkillRollback,
	"pin":       cmdSkillPin,
	"unpin":     cmdSkillUnpin,
}

func cmdSkill(c *cliContext, args []string) (any, []string, error) {
	if len(args) == 0 {
		return nil, nil, apperr.WithHint("usage", "缺少子命令",
			"可用：install, status, check, update, rollback, pin, unpin, uninstall, print")
	}
	fn, ok := skillCommands[args[0]]
	if !ok {
		return nil, nil, apperr.WithHint("usage", "未知子命令："+args[0],
			"可用：install, status, check, update, rollback, pin, unpin, uninstall, print")
	}
	return fn(c, args[1:])
}

func cmdSkillInstall(c *cliContext, args []string) (any, []string, error) {
	fs := c.flagSet("skill install")
	target := fs.String("target", "auto", "auto, all, or comma-separated agents")
	project := fs.Bool("project", false, "install into ./.agents/skills for this project")
	copyFiles := fs.Bool("copy", false, "copy instead of symlinking into agent directories")
	force := fs.Bool("force", false, "replace an existing installation")
	allowDowngrade := fs.Bool("allow-downgrade", false, "replace a newer installed skill with the bundled one")
	if err := c.parse(fs, args); err != nil {
		return nil, nil, err
	}
	var targets []string
	for _, t := range strings.Split(*target, ",") {
		if t = strings.TrimSpace(t); t != "" {
			targets = append(targets, t)
		}
	}
	result, err := installSkill(skillInstallOptions{
		Targets: targets, Project: *project, Copy: *copyFiles, Force: *force,
		AllowDowngrade: *allowDowngrade,
	})
	if err != nil {
		return nil, nil, err
	}
	return result, nil, nil
}

func cmdSkillStatus(c *cliContext, args []string) (any, []string, error) {
	fs := c.flagSet("skill status")
	if err := c.parse(fs, args); err != nil {
		return nil, nil, err
	}
	status := skillStatus()
	// Agent directories that link to the canonical copy are part of the
	// status too: a link is what makes the skill visible to that agent.
	seen := map[string]bool{}
	for _, p := range status.Paths {
		seen[p] = true
	}
	for _, t := range append(globalSkillTargets(), projectSkillTargets()...) {
		link := filepath.Join(t.Dir, skillName)
		if _, err := os.Stat(link); err != nil {
			continue
		}
		if seen[link] {
			continue
		}
		status.Paths = append(status.Paths, link)
		seen[link] = true
	}
	return status, nil, nil
}

func cmdSkillUninstall(c *cliContext, args []string) (any, []string, error) {
	fs := c.flagSet("skill uninstall")
	force := fs.Bool("force", false, "remove even if the files were edited")
	if err := c.parse(fs, args); err != nil {
		return nil, nil, err
	}
	removed, err := uninstallSkill(*force)
	if err != nil {
		return nil, nil, err
	}
	return map[string]any{"removed": removed}, nil, nil
}

func cmdSkillPrint(c *cliContext, args []string) (any, []string, error) {
	fs := c.flagSet("skill print")
	file := fs.String("file", "SKILL.md", "file inside the skill, such as references/cli.md")
	if err := c.parse(fs, args); err != nil {
		return nil, nil, err
	}
	content, err := readSkillFile(*file)
	if err != nil {
		return nil, nil, err
	}
	return map[string]any{"file": *file, "content": content}, nil, nil
}

func cmdSkillCheck(c *cliContext, args []string) (any, []string, error) {
	fs := c.flagSet("skill check")
	allowUnsigned := fs.Bool("allow-unsigned", false, "accept a manifest without a signature (development only)")
	channel := fs.String("channel", "", "stable or beta")
	if err := c.parse(fs, args); err != nil {
		return nil, nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	if *channel != "" {
		state := loadSkillState()
		state.Channel = *channel
		_ = saveSkillState(state)
	}
	result, err := checkSkillUpdate(ctx, *allowUnsigned)
	if err != nil {
		return nil, nil, err
	}
	return result, nil, nil
}

func cmdSkillUpdate(c *cliContext, args []string) (any, []string, error) {
	fs := c.flagSet("skill update")
	checkOnly := fs.Bool("check", false, "only check for an update")
	force := fs.Bool("force", false, "install even if pinned or incompatible")
	allowUnsigned := fs.Bool("allow-unsigned", false, "accept an unsigned manifest (development only)")
	copyFiles := fs.Bool("copy", false, "also refresh copies in agent directories")
	channel := fs.String("channel", "", "stable or beta")
	if err := c.parse(fs, args); err != nil {
		return nil, nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	if *checkOnly {
		result, err := checkSkillUpdate(ctx, *allowUnsigned)
		if err != nil {
			return nil, nil, err
		}
		return result, nil, nil
	}
	result, err := applySkillUpdate(ctx, skillUpdateOptions{
		Force: *force, AllowUnsigned: *allowUnsigned, Copy: *copyFiles, Channel: *channel,
	})
	if err != nil {
		return nil, nil, err
	}
	return result, result.Warnings, nil
}

func cmdSkillRollback(c *cliContext, args []string) (any, []string, error) {
	fs := c.flagSet("skill rollback")
	if err := c.parse(fs, args); err != nil {
		return nil, nil, err
	}
	from, to, err := rollbackSkill()
	if err != nil {
		return nil, nil, err
	}
	return map[string]any{"from": from, "to": to, "path": globalSkillDir()}, nil, nil
}

func cmdSkillPin(c *cliContext, args []string) (any, []string, error) {
	fs := c.flagSet("skill pin")
	if err := c.parse(fs, args); err != nil {
		return nil, nil, err
	}
	if fs.NArg() != 1 {
		return nil, nil, apperr.WithHint("usage", "用法：transreader skill pin 1.4.0", "")
	}
	state, err := pinSkill(fs.Arg(0))
	if err != nil {
		return nil, nil, err
	}
	return map[string]any{"pinned": state.PinnedVersion}, nil, nil
}

func cmdSkillUnpin(c *cliContext, args []string) (any, []string, error) {
	fs := c.flagSet("skill unpin")
	if err := c.parse(fs, args); err != nil {
		return nil, nil, err
	}
	state, err := unpinSkill()
	if err != nil {
		return nil, nil, err
	}
	return map[string]any{"pinned": state.PinnedVersion}, nil, nil
}
