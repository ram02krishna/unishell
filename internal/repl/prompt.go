package repl

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// DefaultPromptFormat is the default configurable prompt template.
const DefaultPromptFormat = "[{dialect}] {cwd}{git}{status}> "

// PromptConfig configures prompt rendering placeholders and colors.
type PromptConfig struct {
	Format    string
	Secondary string
	UseColor  bool
}

// DefaultPromptConfig returns a PromptConfig honoring UNISHELL_PROMPT if set.
func DefaultPromptConfig(useColor bool) PromptConfig {
	format := os.Getenv("UNISHELL_PROMPT")
	if strings.TrimSpace(format) == "" {
		format = DefaultPromptFormat
	}
	return PromptConfig{
		Format:    format,
		Secondary: "...> ",
		UseColor:  useColor,
	}
}

// GitBranch walks upward from dir reading .git/HEAD directly (without shelling
// out to git) and returns the active branch name or short detached commit SHA.
func GitBranch(dir string) string {
	if dir == "" {
		return ""
	}
	cur := filepath.Clean(dir)
	for {
		gitPath := filepath.Join(cur, ".git")
		info, err := os.Stat(gitPath)
		if err == nil {
			headPath := filepath.Join(gitPath, "HEAD")
			if !info.IsDir() {
				// Git worktree or submodule: .git is a file containing "gitdir: <path>".
				if raw, rErr := os.ReadFile(gitPath); rErr == nil {
					line := strings.TrimSpace(string(raw))
					if strings.HasPrefix(line, "gitdir:") {
						gd := strings.TrimSpace(strings.TrimPrefix(line, "gitdir:"))
						if !filepath.IsAbs(gd) {
							gd = filepath.Join(cur, gd)
						}
						headPath = filepath.Join(gd, "HEAD")
					}
				}
			}
			if headBytes, hErr := os.ReadFile(headPath); hErr == nil {
				return parseGitHEAD(string(headBytes))
			}
			return ""
		}

		parent := filepath.Dir(cur)
		if parent == cur {
			return ""
		}
		cur = parent
	}
}

func parseGitHEAD(content string) string {
	line := strings.TrimSpace(content)
	if line == "" {
		return ""
	}
	const refPrefix = "ref: "
	if strings.HasPrefix(line, refPrefix) {
		ref := strings.TrimPrefix(line, refPrefix)
		const headsPrefix = "refs/heads/"
		if strings.HasPrefix(ref, headsPrefix) {
			return strings.TrimPrefix(ref, headsPrefix)
		}
		return filepath.Base(ref)
	}
	if len(line) > 7 {
		return line[:7]
	}
	return line
}

// RenderPrompt expands prompt template placeholders for dialect, cwd, git branch,
// and last exit code.
func RenderPrompt(cfg PromptConfig, dialectName, cwd string, lastExit int) string {
	tmpl := cfg.Format
	if tmpl == "" {
		tmpl = DefaultPromptFormat
	}
	if dialectName == "" {
		dialectName = "auto"
	}

	slashCWD := filepath.ToSlash(cwd)
	shortCWD := slashCWD
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		slashHome := filepath.ToSlash(home)
		if slashCWD == slashHome {
			shortCWD = "~"
		} else if strings.HasPrefix(slashCWD, slashHome+"/") {
			shortCWD = "~" + strings.TrimPrefix(slashCWD, slashHome)
		}
	}

	branch := GitBranch(cwd)
	gitSegment := ""
	if branch != "" {
		gitSegment = fmt.Sprintf(" git:(%s)", branch)
	}

	statusSegment := ""
	if lastExit != 0 {
		statusSegment = fmt.Sprintf(" [%d]", lastExit)
	}

	if cfg.UseColor {
		dialectName = "\x1b[36m" + dialectName + "\x1b[0m"
		shortCWD = "\x1b[34m" + shortCWD + "\x1b[0m"
		if gitSegment != "" {
			gitSegment = " \x1b[35mgit:(" + branch + ")\x1b[0m"
		}
		if statusSegment != "" {
			statusSegment = " \x1b[31m[" + strconv.Itoa(lastExit) + "]\x1b[0m"
		}
	}

	r := strings.NewReplacer(
		"{dialect}", dialectName,
		"{cwd}", shortCWD,
		"{full_cwd}", slashCWD,
		"{git}", gitSegment,
		"{branch}", branch,
		"{status}", statusSegment,
		"{exit}", strconv.Itoa(lastExit),
	)
	return r.Replace(tmpl)
}
