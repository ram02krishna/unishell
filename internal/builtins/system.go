package builtins

import (
	"bufio"
	"context"
	"fmt"
	"io/fs"
	"os"
	"os/user"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/ram02krishna/unishell/internal/proc"
)

// --- ps ---

type psCommand struct{}

func (psCommand) Name() string { return "ps" }

// Unsupported flags: -e, -f, -o, -p, --forest.
func (psCommand) Run(_ context.Context, env *Env, inv Invocation, streams IO) int {
	streams = streams.Normalize()
	if wantsHelp(inv.Args) {
		printHelp(streams.Out, "ps [aux] [name-filter]",
			"List running processes with PID, name, CPU%, and memory.",
			[]string{
				"aux            BSD-style detailed output (includes USER, MEM%, STATUS)",
				"-f, --filter   filter processes by name substring",
			},
			[]string{"-e", "-o", "-p", "--forest"})
		return 0
	}

	bsdFull := false
	filter := ""
	isBSD := env.IsBSD()

	for i := 0; i < len(inv.Args); i++ {
		a := inv.Args[i]
		switch {
		case a == "aux" || a == "-aux":
			if a == "aux" && !isBSD {
				// Allow BSD-style `ps aux` when passed explicitly, and in Mac mode.
				bsdFull = true
			} else {
				bsdFull = true
			}
		case a == "-f" || a == "--filter":
			if i+1 >= len(inv.Args) {
				fmt.Fprintf(streams.Err, "ps: %s requires a filter value\n", a)
				return 2
			}
			i++
			filter = inv.Args[i]
		case strings.HasPrefix(a, "--filter="):
			filter = strings.TrimPrefix(a, "--filter=")
		case strings.HasPrefix(a, "-"):
			fmt.Fprintf(streams.Err, "ps: unsupported option %q\n", a)
			return 2
		default:
			filter = a
		}
	}

	procs, err := proc.ListProcesses(filter)
	if err != nil {
		fmt.Fprintf(streams.Err, "ps: %v\n", err)
		return 1
	}

	if bsdFull {
		fmt.Fprintf(streams.Out, "%-12s %7s %6s %5s %8s %-8s %s\n",
			"USER", "PID", "CPU%", "MEM%", "RSS", "STATUS", "NAME")
		for _, p := range procs {
			fmt.Fprintf(streams.Out, "%-12s %7d %5.1f%% %4.1f%% %8s %-8s %s\n",
				truncateCol(p.User, 12),
				p.PID,
				p.CPUPercent,
				p.MemPercent,
				formatHumanSize(int64(p.MemBytes)),
				truncateCol(p.Status, 8),
				p.Name,
			)
		}
		return 0
	}

	fmt.Fprintf(streams.Out, "%7s %-24s %6s %8s\n", "PID", "NAME", "CPU%", "MEM")
	for _, p := range procs {
		fmt.Fprintf(streams.Out, "%7d %-24s %5.1f%% %8s\n",
			p.PID,
			truncateCol(p.Name, 24),
			p.CPUPercent,
			formatHumanSize(int64(p.MemBytes)),
		)
	}
	return 0
}

func truncateCol(s string, max int) string {
	if len(s) <= max {
		return s
	}
	if max <= 1 {
		return s[:max]
	}
	return s[:max]
}

// --- kill ---

type killCommand struct{}

func (killCommand) Name() string { return "kill" }

// Unsupported flags: -l, -L.
func (killCommand) Run(_ context.Context, _ *Env, inv Invocation, streams IO) int {
	streams = streams.Normalize()
	if wantsHelp(inv.Args) {
		printHelp(streams.Out, "kill [-SIGNAL] <pid|name> ...",
			"Send a signal (Unix) or terminate (Windows) processes by PID or name (asks confirmation for names).",
			[]string{"-9, -KILL, -TERM, -INT  signal to send (default TERM)"},
			[]string{"-l", "-L"})
		return 0
	}

	sig := proc.SigTerm
	var targets []string

	for i := 0; i < len(inv.Args); i++ {
		a := inv.Args[i]
		if a == "-s" {
			if i+1 >= len(inv.Args) {
				fmt.Fprintln(streams.Err, "kill: -s requires a signal name")
				return 2
			}
			i++
			parsed, err := proc.ParseSignal(inv.Args[i])
			if err != nil {
				fmt.Fprintf(streams.Err, "kill: %v\n", err)
				return 2
			}
			sig = parsed
			continue
		}
		if strings.HasPrefix(a, "-") && len(a) > 1 {
			parsed, err := proc.ParseSignal(a)
			if err != nil {
				fmt.Fprintf(streams.Err, "kill: %v\n", err)
				return 2
			}
			sig = parsed
			continue
		}
		targets = append(targets, a)
	}

	if len(targets) == 0 {
		fmt.Fprintln(streams.Err, "kill: missing PID or process name")
		return 2
	}

	reader := bufio.NewReader(streams.In)
	exitCode := 0

	for _, target := range targets {
		if pidNum, err := strconv.ParseInt(target, 10, 32); err == nil {
			if kErr := proc.KillPID(int32(pidNum), sig); kErr != nil {
				fmt.Fprintf(streams.Err, "kill: %v\n", kErr)
				exitCode = 1
			}
			continue
		}

		matches, err := proc.FindProcessesByName(target)
		if err != nil {
			fmt.Fprintf(streams.Err, "kill: %v\n", err)
			exitCode = 1
			continue
		}
		if len(matches) == 0 {
			fmt.Fprintf(streams.Err, "kill: no process matching %q\n", target)
			exitCode = 1
			continue
		}

		var pidLabels []string
		for _, m := range matches {
			pidLabels = append(pidLabels, fmt.Sprintf("%d:%s", m.PID, m.Name))
		}
		fmt.Fprintf(streams.Out, "Kill %d process(es) [%s]? [y/N]: ", len(matches), strings.Join(pidLabels, ", "))

		reply, _ := reader.ReadString('\n')
		ans := strings.ToLower(strings.TrimSpace(reply))
		if ans != "y" && ans != "yes" {
			fmt.Fprintln(streams.Err, "kill: aborted")
			exitCode = 1
			continue
		}

		for _, m := range matches {
			if kErr := proc.KillPID(m.PID, sig); kErr != nil {
				fmt.Fprintf(streams.Err, "kill: %v\n", kErr)
				exitCode = 1
			}
		}
	}
	return exitCode
}

// --- df ---

type dfCommand struct{}

func (dfCommand) Name() string { return "df" }

// Unsupported flags: -i, -T, -x, -t.
func (dfCommand) Run(_ context.Context, _ *Env, inv Invocation, streams IO) int {
	streams = streams.Normalize()
	if wantsHelp(inv.Args) {
		printHelp(streams.Out, "df [-h]",
			"Report filesystem disk space usage across mounted drives.",
			[]string{"-h  print sizes in human-readable format"},
			[]string{"-i", "-T", "-x", "-t"})
		return 0
	}

	human := false
	for _, a := range inv.Args {
		switch a {
		case "-h":
			human = true
		default:
			if strings.HasPrefix(a, "-") {
				fmt.Fprintf(streams.Err, "df: invalid option %q\n", a)
				return 2
			}
		}
	}

	disks, err := proc.ListDisks()
	if err != nil {
		fmt.Fprintf(streams.Err, "df: %v\n", err)
		return 1
	}

	fmt.Fprintf(streams.Out, "%-20s %10s %10s %10s %6s %s\n",
		"Filesystem", "Size", "Used", "Avail", "Use%", "Mounted on")
	for _, d := range disks {
		fmtSize := func(v uint64) string {
			if human {
				return formatHumanSize(int64(v))
			}
			return strconv.FormatUint(v/1024, 10) + "K"
		}
		fmt.Fprintf(streams.Out, "%-20s %10s %10s %10s %5.0f%% %s\n",
			truncateCol(d.Filesystem, 20),
			fmtSize(d.Total),
			fmtSize(d.Used),
			fmtSize(d.Free),
			d.UsedPercent,
			d.Mountpoint,
		)
	}
	return 0
}

// --- du ---

type duCommand struct{}

func (duCommand) Name() string { return "du" }

// Unsupported flags: -d, --max-depth, -L, -x.
func (duCommand) Run(_ context.Context, _ *Env, inv Invocation, streams IO) int {
	streams = streams.Normalize()
	if wantsHelp(inv.Args) {
		printHelp(streams.Out, "du [-sha] [path ...]",
			"Estimate file and directory space usage.",
			[]string{
				"-s  display only a total for each argument",
				"-h  print sizes in human-readable format",
				"-a  write counts for all files, not just directories",
			},
			[]string{"-d", "--max-depth", "-L", "-x"})
		return 0
	}

	var summary, human, allFiles bool
	var paths []string
	for _, a := range inv.Args {
		if strings.HasPrefix(a, "-") && len(a) > 1 {
			for _, ch := range a[1:] {
				switch ch {
				case 's':
					summary = true
				case 'h':
					human = true
				case 'a':
					allFiles = true
				default:
					fmt.Fprintf(streams.Err, "du: invalid option -- %q\n", ch)
					return 2
				}
			}
			continue
		}
		paths = append(paths, a)
	}
	if len(paths) == 0 {
		paths = []string{"."}
	}

	formatDU := func(bytes int64) string {
		if human {
			return formatHumanSize(bytes)
		}
		kb := (bytes + 1023) / 1024
		return strconv.FormatInt(kb, 10)
	}

	exitCode := 0
	for _, root := range paths {
		dirSizes := map[string]int64{}
		var order []string
		var total int64

		err := filepath.WalkDir(root, func(p string, d fs.DirEntry, wErr error) error {
			if wErr != nil {
				return wErr
			}
			info, iErr := d.Info()
			if iErr != nil {
				return iErr
			}
			if d.IsDir() {
				if _, seen := dirSizes[p]; !seen {
					dirSizes[p] = 0
					order = append(order, p)
				}
				return nil
			}
			sz := info.Size()
			total += sz
			if !summary && allFiles {
				fmt.Fprintf(streams.Out, "%s\t%s\n", formatDU(sz), toSlash(p))
			}
			for cur := filepath.Dir(p); ; cur = filepath.Dir(cur) {
				if _, ok := dirSizes[cur]; ok {
					dirSizes[cur] += sz
				}
				if cur == root || cur == filepath.Dir(cur) {
					break
				}
			}
			return nil
		})
		if err != nil {
			fmt.Fprintf(streams.Err, "du: %s: %v\n", toSlash(root), err)
			exitCode = 1
			continue
		}

		if summary {
			fmt.Fprintf(streams.Out, "%s\t%s\n", formatDU(total), toSlash(root))
			continue
		}
		sort.Slice(order, func(i, j int) bool {
			return toSlash(order[i]) < toSlash(order[j])
		})
		for _, d := range order {
			fmt.Fprintf(streams.Out, "%s\t%s\n", formatDU(dirSizes[d]), toSlash(d))
		}
	}
	return exitCode
}

// --- uptime ---

type uptimeCommand struct{}

func (uptimeCommand) Name() string { return "uptime" }

// Unsupported flags: -p, -s.
func (uptimeCommand) Run(_ context.Context, _ *Env, inv Invocation, streams IO) int {
	streams = streams.Normalize()
	if wantsHelp(inv.Args) {
		printHelp(streams.Out, "uptime", "Tell how long the system has been running.", nil, []string{"-p", "-s"})
		return 0
	}
	if len(inv.Args) > 0 {
		fmt.Fprintf(streams.Err, "uptime: unexpected argument %q\n", inv.Args[0])
		return 2
	}

	info, err := proc.GetUptime()
	if err != nil {
		fmt.Fprintf(streams.Err, "uptime: %v\n", err)
		return 1
	}

	dur := info.Uptime.Round(time.Second)
	days := dur / (24 * time.Hour)
	dur -= days * 24 * time.Hour
	hours := dur / time.Hour
	dur -= hours * time.Hour
	mins := dur / time.Minute

	nowStr := time.Now().Format("15:04:05")
	if info.HasLoad {
		fmt.Fprintf(streams.Out, " %s up %d days, %2d:%02d, load average: %.2f, %.2f, %.2f\n",
			nowStr, days, hours, mins, info.Load1, info.Load5, info.Load15)
	} else {
		fmt.Fprintf(streams.Out, " %s up %d days, %2d:%02d\n",
			nowStr, days, hours, mins)
	}
	return 0
}

// --- whoami ---

type whoamiCommand struct{}

func (whoamiCommand) Name() string { return "whoami" }

func (whoamiCommand) Run(_ context.Context, env *Env, inv Invocation, streams IO) int {
	streams = streams.Normalize()
	if wantsHelp(inv.Args) {
		printHelp(streams.Out, "whoami", "Print the current user name.", nil, nil)
		return 0
	}
	if len(inv.Args) > 0 {
		fmt.Fprintln(streams.Err, "whoami: too many arguments")
		return 2
	}

	u, err := user.Current()
	if err == nil && u.Username != "" {
		fmt.Fprintln(streams.Out, u.Username)
		return 0
	}
	for _, k := range []string{"USER", "USERNAME"} {
		if v, ok := env.Get(k); ok && v != "" {
			fmt.Fprintln(streams.Out, v)
			return 0
		}
	}
	fmt.Fprintf(streams.Err, "whoami: %v\n", err)
	return 1
}

// --- hostname ---

type hostnameCommand struct{}

func (hostnameCommand) Name() string { return "hostname" }

// Unsupported flags: -s, -f, -i, -I.
func (hostnameCommand) Run(_ context.Context, _ *Env, inv Invocation, streams IO) int {
	streams = streams.Normalize()
	if wantsHelp(inv.Args) {
		printHelp(streams.Out, "hostname", "Print the system host name.", nil, []string{"-s", "-f", "-i", "-I"})
		return 0
	}
	if len(inv.Args) > 0 {
		fmt.Fprintln(streams.Err, "hostname: setting hostname or extra flags are unsupported")
		return 2
	}
	h, err := os.Hostname()
	if err != nil {
		fmt.Fprintf(streams.Err, "hostname: %v\n", err)
		return 1
	}
	fmt.Fprintln(streams.Out, h)
	return 0
}

// --- env ---

type envCommand struct{}

func (envCommand) Name() string { return "env" }

// Unsupported flags: -i, -u, -0.
func (envCommand) Run(_ context.Context, env *Env, inv Invocation, streams IO) int {
	streams = streams.Normalize()
	if wantsHelp(inv.Args) {
		printHelp(streams.Out, "env", "Print shell environment variables.", nil, []string{"-i", "-u", "-0"})
		return 0
	}
	if len(inv.Args) > 0 {
		fmt.Fprintf(streams.Err, "env: unexpected argument %q\n", inv.Args[0])
		return 2
	}
	if env == nil {
		return 0
	}
	for _, entry := range env.Environ() {
		fmt.Fprintln(streams.Out, entry)
	}
	return 0
}

// --- netinfo ---

type netinfoCommand struct{}

func (netinfoCommand) Name() string { return "netinfo" }

func (netinfoCommand) Run(_ context.Context, _ *Env, inv Invocation, streams IO) int {
	streams = streams.Normalize()
	if wantsHelp(inv.Args) {
		printHelp(streams.Out, "netinfo [--bsd] [interface]",
			"Display network interfaces, MAC addresses, state, and IP addresses.",
			[]string{"--bsd  format output like BSD ifconfig"}, nil)
		return 0
	}

	bsdFormat := false
	filter := ""
	for _, a := range inv.Args {
		switch {
		case a == "--bsd":
			bsdFormat = true
		case strings.HasPrefix(a, "-"):
			fmt.Fprintf(streams.Err, "netinfo: unknown option %q\n", a)
			return 2
		case filter == "":
			filter = a
		default:
			fmt.Fprintln(streams.Err, "netinfo: too many arguments")
			return 2
		}
	}

	ifaces, err := proc.ListInterfaces()
	if err != nil {
		fmt.Fprintf(streams.Err, "netinfo: %v\n", err)
		return 1
	}

	matched := 0
	for _, iface := range ifaces {
		if filter != "" && !strings.EqualFold(iface.Name, filter) {
			continue
		}
		matched++
		if bsdFormat {
			flagsStr := "BROADCAST,SIMPLEX,MULTICAST"
			if iface.Up {
				flagsStr = "UP," + flagsStr + ",RUNNING"
			}
			fmt.Fprintf(streams.Out, "%s: flags=8863<%s> mtu %d\n", iface.Name, flagsStr, iface.MTU)
			if iface.MAC != "" {
				fmt.Fprintf(streams.Out, "\tether %s\n", iface.MAC)
			}
			for _, addr := range iface.Addrs {
				if strings.Contains(addr, ":") {
					fmt.Fprintf(streams.Out, "\tinet6 %s\n", addr)
				} else {
					fmt.Fprintf(streams.Out, "\tinet %s\n", addr)
				}
			}
			continue
		}

		state := "DOWN"
		if iface.Up {
			state = "UP"
		}
		mac := iface.MAC
		if mac == "" {
			mac = "-"
		}
		addrs := strings.Join(iface.Addrs, ", ")
		if addrs == "" {
			addrs = "-"
		}
		fmt.Fprintf(streams.Out, "%s: state=%s mtu=%d mac=%s addrs=[%s]\n",
			iface.Name, state, iface.MTU, mac, addrs)
	}
	if filter != "" && matched == 0 {
		fmt.Fprintf(streams.Err, "netinfo: interface %q not found\n", filter)
		return 1
	}
	return 0
}
