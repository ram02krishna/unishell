package main

import (
	"bufio"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: helper <subcommand> [args...]")
		os.Exit(2)
	}

	sub := os.Args[1]
	args := os.Args[2:]

	switch sub {
	case "emit":
		for _, a := range args {
			fmt.Println(a)
		}
	case "emit-both":
		if len(args) >= 1 {
			fmt.Fprintln(os.Stdout, args[0])
		}
		if len(args) >= 2 {
			fmt.Fprintln(os.Stderr, args[1])
		}
	case "upper":
		sc := bufio.NewScanner(os.Stdin)
		for sc.Scan() {
			fmt.Println(strings.ToUpper(sc.Text()))
		}
		if err := sc.Err(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	case "prefix":
		pref := ""
		if len(args) > 0 {
			pref = args[0]
		}
		sc := bufio.NewScanner(os.Stdin)
		for sc.Scan() {
			fmt.Println(pref + sc.Text())
		}
	case "count":
		n := 0
		sc := bufio.NewScanner(os.Stdin)
		for sc.Scan() {
			n++
		}
		fmt.Println(n)
	case "exit":
		code := 0
		if len(args) > 0 {
			var err error
			code, err = strconv.Atoi(args[0])
			if err != nil {
				fmt.Fprintln(os.Stderr, "invalid exit code")
				os.Exit(2)
			}
		}
		os.Exit(code)
	case "sleep":
		ms := 50
		if len(args) > 0 {
			if v, err := strconv.Atoi(args[0]); err == nil {
				ms = v
			}
		}
		time.Sleep(time.Duration(ms) * time.Millisecond)
	case "ready-sleep":
		fmt.Println("ready")
		_ = os.Stdout.Sync()
		time.Sleep(30 * time.Second)
	case "echo-args":
		for i, a := range args {
			fmt.Printf("%d:%s\n", i, a)
		}
	case "getenv":
		if len(args) > 0 {
			fmt.Println(os.Getenv(args[0]))
		}
	case "pwd":
		wd, err := os.Getwd()
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		fmt.Println(wd)
	default:
		fmt.Fprintf(os.Stderr, "unknown subcommand %q\n", sub)
		os.Exit(2)
	}
}
