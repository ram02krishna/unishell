package builtins

import (
	"context"
	"fmt"
	"os"
	"runtime"
	"sort"
	"strconv"
	"strings"
)

type testCommand struct{}

func (testCommand) Name() string { return "test" }

func (testCommand) Run(_ context.Context, _ *Env, inv Invocation, streams IO) int {
	streams = streams.Normalize()
	if wantsHelp(inv.Args) {
		printHelp(streams.Out, "test <expression>",
			"Evaluate conditional file, string, and integer test expressions.",
			[]string{
				"-e/-f/-d/-s/-L file  file existence and type checks",
				"-r/-w/-x file        file permission checks",
				"-z/-n str            empty or non-empty string checks",
				"a = b, a != b        string equality and inequality",
				"a -eq/-ne/-lt/-le/-gt/-ge b  integer comparisons",
				"! expr, -a, -o       negation and logical conjunction/disjunction",
			},
			[]string{"([[ ... ]] extended bash syntax)"})
		return 0
	}
	ok, err := evalTestExpr(inv.Args)
	if err != nil {
		fmt.Fprintf(streams.Err, "test: %v\n", err)
		return 2
	}
	if ok {
		return 0
	}
	return 1
}

type bracketCommand struct{}

func (bracketCommand) Name() string { return "[" }

func (bracketCommand) Run(_ context.Context, _ *Env, inv Invocation, streams IO) int {
	streams = streams.Normalize()
	if len(inv.Args) == 1 && inv.Args[0] == "--help" {
		printHelp(streams.Out, "[ <expression> ]",
			"Evaluate conditional test expression enclosed by '[' and ']'.",
			nil, []string{"([[ ... ]] extended bash syntax)"})
		return 0
	}
	if len(inv.Args) == 0 || inv.Args[len(inv.Args)-1] != "]" {
		fmt.Fprintln(streams.Err, "[: missing ']'")
		return 2
	}
	exprArgs := inv.Args[:len(inv.Args)-1]
	if wantsHelp(exprArgs) {
		printHelp(streams.Out, "[ <expression> ]",
			"Evaluate conditional test expression enclosed by '[' and ']'.",
			nil, []string{"([[ ... ]] extended bash syntax)"})
		return 0
	}
	ok, err := evalTestExpr(exprArgs)
	if err != nil {
		fmt.Fprintf(streams.Err, "[: %v\n", err)
		return 2
	}
	if ok {
		return 0
	}
	return 1
}

func evalTestExpr(args []string) (bool, error) {
	if len(args) == 0 {
		return false, nil
	}
	val, rest, err := parseTestOr(args)
	if err != nil {
		return false, err
	}
	if len(rest) > 0 {
		return false, fmt.Errorf("unexpected argument %q", rest[0])
	}
	return val, nil
}

func parseTestOr(args []string) (bool, []string, error) {
	left, rest, err := parseTestAnd(args)
	if err != nil {
		return false, nil, err
	}
	for len(rest) > 0 && rest[0] == "-o" {
		right, nextRest, err := parseTestAnd(rest[1:])
		if err != nil {
			return false, nil, err
		}
		left = left || right
		rest = nextRest
	}
	return left, rest, nil
}

func parseTestAnd(args []string) (bool, []string, error) {
	left, rest, err := parseTestNot(args)
	if err != nil {
		return false, nil, err
	}
	for len(rest) > 0 && rest[0] == "-a" {
		right, nextRest, err := parseTestNot(rest[1:])
		if err != nil {
			return false, nil, err
		}
		left = left && right
		rest = nextRest
	}
	return left, rest, nil
}

func parseTestNot(args []string) (bool, []string, error) {
	if len(args) > 0 && args[0] == "!" {
		if len(args) == 1 {
			return false, nil, fmt.Errorf("missing operand after '!'")
		}
		val, rest, err := parseTestNot(args[1:])
		return !val, rest, err
	}
	return parseTestPrimary(args)
}

func parseTestPrimary(args []string) (bool, []string, error) {
	if len(args) == 0 {
		return false, nil, fmt.Errorf("missing expression operand")
	}

	if len(args) >= 3 && args[0] == "(" {
		val, rest, err := parseTestOr(args[1:])
		if err != nil {
			return false, nil, err
		}
		if len(rest) == 0 || rest[0] != ")" {
			return false, nil, fmt.Errorf("missing ')'")
		}
		return val, rest[1:], nil
	}

	if len(args) >= 3 && isBinaryTestOp(args[1]) {
		ok, err := evalBinaryTest(args[0], args[1], args[2])
		if err != nil {
			return false, nil, err
		}
		return ok, args[3:], nil
	}

	if len(args) >= 2 && isUnaryTestOp(args[0]) {
		ok, err := evalUnaryTest(args[0], args[1])
		if err != nil {
			return false, nil, err
		}
		return ok, args[2:], nil
	}

	return args[0] != "", args[1:], nil
}

func isUnaryTestOp(op string) bool {
	switch op {
	case "-z", "-n", "-e", "-f", "-d", "-s", "-L", "-h", "-r", "-w", "-x":
		return true
	default:
		return false
	}
}

func isBinaryTestOp(op string) bool {
	switch op {
	case "=", "==", "!=", "-eq", "-ne", "-lt", "-le", "-gt", "-ge":
		return true
	default:
		return false
	}
}

func evalUnaryTest(op, operand string) (bool, error) {
	switch op {
	case "-z":
		return len(operand) == 0, nil
	case "-n":
		return len(operand) > 0, nil
	case "-e":
		_, err := os.Stat(operand)
		return err == nil, nil
	case "-f":
		info, err := os.Stat(operand)
		return err == nil && info.Mode().IsRegular(), nil
	case "-d":
		info, err := os.Stat(operand)
		return err == nil && info.IsDir(), nil
	case "-s":
		info, err := os.Stat(operand)
		return err == nil && info.Size() > 0, nil
	case "-L", "-h":
		info, err := os.Lstat(operand)
		return err == nil && info.Mode()&os.ModeSymlink != 0, nil
	case "-r":
		info, err := os.Stat(operand)
		if err != nil {
			return false, nil
		}
		return info.Mode().Perm()&0o444 != 0, nil
	case "-w":
		info, err := os.Stat(operand)
		if err != nil {
			return false, nil
		}
		return info.Mode().Perm()&0o222 != 0, nil
	case "-x":
		info, err := os.Stat(operand)
		if err != nil {
			return false, nil
		}
		if runtime.GOOS == "windows" && info.Mode().IsRegular() {
			ext := strings.ToLower(operand)
			if strings.HasSuffix(ext, ".exe") || strings.HasSuffix(ext, ".bat") || strings.HasSuffix(ext, ".cmd") || strings.HasSuffix(ext, ".ps1") {
				return true, nil
			}
		}
		return info.Mode().Perm()&0o111 != 0, nil
	default:
		return false, fmt.Errorf("unknown unary operator %q", op)
	}
}

func evalBinaryTest(left, op, right string) (bool, error) {
	switch op {
	case "=", "==":
		return left == right, nil
	case "!=":
		return left != right, nil
	case "-eq", "-ne", "-lt", "-le", "-gt", "-ge":
		a, err := strconv.ParseInt(strings.TrimSpace(left), 10, 64)
		if err != nil {
			return false, fmt.Errorf("%q: integer expression expected", left)
		}
		b, err := strconv.ParseInt(strings.TrimSpace(right), 10, 64)
		if err != nil {
			return false, fmt.Errorf("%q: integer expression expected", right)
		}
		switch op {
		case "-eq":
			return a == b, nil
		case "-ne":
			return a != b, nil
		case "-lt":
			return a < b, nil
		case "-le":
			return a <= b, nil
		case "-gt":
			return a > b, nil
		case "-ge":
			return a >= b, nil
		}
	}
	return false, fmt.Errorf("unknown binary operator %q", op)
}

type localCommand struct{}

func (localCommand) Name() string { return "local" }

// Unsupported flags: -r, -x, -i, -a, -A.
func (localCommand) Run(_ context.Context, env *Env, inv Invocation, streams IO) int {
	streams = streams.Normalize()
	if wantsHelp(inv.Args) {
		printHelp(streams.Out, "local [NAME[=VALUE] ...]",
			"Declare local variables scoped to the current function.",
			nil, []string{"-r", "-x", "-i", "-a", "-A"})
		return 0
	}
	if env == nil || env.FuncDepth() == 0 {
		fmt.Fprintln(streams.Err, "local: can only be used in a function")
		return 1
	}
	if len(inv.Args) == 0 {
		return 0
	}

	code := 0
	for _, arg := range inv.Args {
		key, val, hasEq := strings.Cut(arg, "=")
		if !isValidEnvKey(key) {
			fmt.Fprintf(streams.Err, "local: %q: not a valid identifier\n", arg)
			code = 1
			continue
		}
		if !env.DeclareLocal(key, val, hasEq) {
			fmt.Fprintln(streams.Err, "local: can only be used in a function")
			return 1
		}
	}
	return code
}

type returnCommand struct{}

func (returnCommand) Name() string { return "return" }

func (returnCommand) Run(_ context.Context, env *Env, inv Invocation, streams IO) int {
	streams = streams.Normalize()
	if wantsHelp(inv.Args) {
		printHelp(streams.Out, "return [code]",
			"Return from the current shell function with optional status code.", nil, nil)
		return 0
	}
	if len(inv.Args) > 1 {
		fmt.Fprintln(streams.Err, "return: too many arguments")
		return 1
	}
	if env == nil || env.FuncDepth() == 0 {
		fmt.Fprintln(streams.Err, "return: can only `return' from a function")
		return 1
	}

	code := env.LastExitCode()
	if len(inv.Args) == 1 {
		parsed, err := strconv.Atoi(inv.Args[0])
		if err != nil {
			fmt.Fprintf(streams.Err, "return: %s: numeric argument required\n", inv.Args[0])
			env.RequestReturn(2)
			return 2
		}
		code = parsed
	}
	env.RequestReturn(code)
	return code
}

type aliasCommand struct{}

func (aliasCommand) Name() string { return "alias" }

// Unsupported flags: -p.
func (aliasCommand) Run(_ context.Context, env *Env, inv Invocation, streams IO) int {
	streams = streams.Normalize()
	if wantsHelp(inv.Args) {
		printHelp(streams.Out, "alias [name[=value] ...]",
			"Define or display command aliases.", nil, []string{"-p"})
		return 0
	}
	if env == nil {
		return 1
	}
	if len(inv.Args) == 0 {
		aliases := env.Aliases()
		names := make([]string, 0, len(aliases))
		for k := range aliases {
			names = append(names, k)
		}
		sort.Strings(names)
		for _, k := range names {
			fmt.Fprintf(streams.Out, "alias %s='%s'\n", k, aliases[k])
		}
		return 0
	}

	code := 0
	for _, arg := range inv.Args {
		if name, val, ok := strings.Cut(arg, "="); ok {
			if name == "" || strings.ContainsAny(name, " \t\r\n/") {
				fmt.Fprintf(streams.Err, "alias: invalid alias name %q\n", name)
				code = 1
				continue
			}
			env.SetAlias(name, val)
			continue
		}
		val, ok := env.GetAlias(arg)
		if !ok {
			fmt.Fprintf(streams.Err, "alias: %s: not found\n", arg)
			code = 1
			continue
		}
		fmt.Fprintf(streams.Out, "alias %s='%s'\n", arg, val)
	}
	return code
}

type unaliasCommand struct{}

func (unaliasCommand) Name() string { return "unalias" }

func (unaliasCommand) Run(_ context.Context, env *Env, inv Invocation, streams IO) int {
	streams = streams.Normalize()
	if wantsHelp(inv.Args) {
		printHelp(streams.Out, "unalias [-a] name ...",
			"Remove one or all defined aliases.",
			[]string{"-a  remove all alias definitions"}, nil)
		return 0
	}
	if env == nil {
		return 1
	}
	if len(inv.Args) == 0 {
		fmt.Fprintln(streams.Err, "unalias: usage: unalias [-a] name ...")
		return 2
	}

	code := 0
	for _, arg := range inv.Args {
		if arg == "-a" {
			env.Unalias("", true)
			continue
		}
		if !env.Unalias(arg, false) {
			fmt.Fprintf(streams.Err, "unalias: %s: not found\n", arg)
			code = 1
		}
	}
	return code
}

type trueCommand struct{}

func (trueCommand) Name() string { return "true" }

func (trueCommand) Run(_ context.Context, _ *Env, inv Invocation, streams IO) int {
	streams = streams.Normalize()
	if wantsHelp(inv.Args) {
		printHelp(streams.Out, "true", "Return a successful (0) exit status.", nil, nil)
		return 0
	}
	return 0
}

type falseCommand struct{}

func (falseCommand) Name() string { return "false" }

func (falseCommand) Run(_ context.Context, _ *Env, inv Invocation, streams IO) int {
	streams = streams.Normalize()
	if wantsHelp(inv.Args) {
		printHelp(streams.Out, "false", "Return an unsuccessful (1) exit status.", nil, nil)
		return 0
	}
	return 1
}
