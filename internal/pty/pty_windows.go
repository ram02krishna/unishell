//go:build windows

package pty

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"sync"
	"time"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/term"
)

// Windows ConPTY Limitations:
//   - Requires Windows 10 version 1809 (build 17763) or later.
//   - Windows has no SIGWINCH signal, so terminal resize events are forwarded by
//     polling console dimensions and calling ResizePseudoConsole.
//   - Closing the pseudo-console handle flushes remaining output and signals EOF
//     on the output pipe; closing stdin pipe alone does not terminate ConPTY.

// Run executes name with args inside a Windows ConPTY pseudo-console, forwarding
// console resize events and enabling virtual terminal processing.
func Run(ctx context.Context, name string, args, env []string, in io.Reader, out io.Writer) (int, error) {
	if in == nil {
		in = os.Stdin
	}
	if out == nil {
		out = os.Stdout
	}

	resolved, err := exec.LookPath(name)
	if err != nil {
		return 127, err
	}

	var inRead, inWrite windows.Handle
	var outRead, outWrite windows.Handle
	if err := windows.CreatePipe(&inRead, &inWrite, nil, 0); err != nil {
		return 1, fmt.Errorf("CreatePipe(in): %w", err)
	}
	if err := windows.CreatePipe(&outRead, &outWrite, nil, 0); err != nil {
		_ = windows.CloseHandle(inRead)
		_ = windows.CloseHandle(inWrite)
		return 1, fmt.Errorf("CreatePipe(out): %w", err)
	}

	cols, rows := currentTermSize()
	var hPC windows.Handle
	if err := windows.CreatePseudoConsole(windows.Coord{X: int16(cols), Y: int16(rows)}, inRead, outWrite, 0, &hPC); err != nil {
		_ = windows.CloseHandle(inRead)
		_ = windows.CloseHandle(inWrite)
		_ = windows.CloseHandle(outRead)
		_ = windows.CloseHandle(outWrite)
		return 1, fmt.Errorf("CreatePseudoConsole: %w", err)
	}

	// Child uses the ConPTY side; parent keeps only inWrite and outRead.
	_ = windows.CloseHandle(inRead)
	_ = windows.CloseHandle(outWrite)

	var pcClosed sync.Once
	closePC := func() {
		pcClosed.Do(func() {
			windows.ClosePseudoConsole(hPC)
		})
	}
	defer closePC()

	attrList, err := windows.NewProcThreadAttributeList(1)
	if err != nil {
		_ = windows.CloseHandle(inWrite)
		_ = windows.CloseHandle(outRead)
		return 1, fmt.Errorf("NewProcThreadAttributeList: %w", err)
	}
	defer attrList.Delete()

	var pcPtr unsafe.Pointer
	*(*uintptr)(unsafe.Pointer(&pcPtr)) = uintptr(hPC)
	if err := attrList.Update(windows.PROC_THREAD_ATTRIBUTE_PSEUDOCONSOLE, pcPtr, unsafe.Sizeof(hPC)); err != nil {
		_ = windows.CloseHandle(inWrite)
		_ = windows.CloseHandle(outRead)
		return 1, fmt.Errorf("UpdateProcThreadAttribute: %w", err)
	}

	var siEx windows.StartupInfoEx
	siEx.Cb = uint32(unsafe.Sizeof(siEx))
	siEx.Flags = windows.STARTF_USESTDHANDLES
	siEx.ProcThreadAttributeList = attrList.List()

	cmdLine := windows.ComposeCommandLine(append([]string{resolved}, args...))
	cmdLinePtr, err := windows.UTF16PtrFromString(cmdLine)
	if err != nil {
		_ = windows.CloseHandle(inWrite)
		_ = windows.CloseHandle(outRead)
		return 1, err
	}

	var envBlock *uint16
	flags := uint32(windows.EXTENDED_STARTUPINFO_PRESENT)
	if len(env) > 0 {
		blk := buildUTF16EnvBlock(env)
		envBlock = &blk[0]
		flags |= windows.CREATE_UNICODE_ENVIRONMENT
	}

	var pi windows.ProcessInformation
	if err := windows.CreateProcess(
		nil,
		cmdLinePtr,
		nil,
		nil,
		false,
		flags,
		envBlock,
		nil,
		&siEx.StartupInfo,
		&pi,
	); err != nil {
		_ = windows.CloseHandle(inWrite)
		_ = windows.CloseHandle(outRead)
		return 1, fmt.Errorf("CreateProcess: %w", err)
	}
	_ = windows.CloseHandle(pi.Thread)
	defer func() { _ = windows.CloseHandle(pi.Process) }()

	if term.IsTerminal(int(os.Stdin.Fd())) {
		if oldState, rawErr := term.MakeRaw(int(os.Stdin.Fd())); rawErr == nil {
			defer func() { _ = term.Restore(int(os.Stdin.Fd()), oldState) }()
		}
	}

	stopWorkers := make(chan struct{})
	defer close(stopWorkers)

	// Poll console dimensions on Windows (no SIGWINCH) and resize ConPTY.
	go func(initCols, initRows int) {
		ticker := time.NewTicker(150 * time.Millisecond)
		defer ticker.Stop()
		lastCols, lastRows := initCols, initRows
		for {
			select {
			case <-stopWorkers:
				return
			case <-ctx.Done():
				_ = windows.TerminateProcess(pi.Process, 130)
				return
			case <-ticker.C:
				c, r := currentTermSize()
				if c != lastCols || r != lastRows {
					lastCols, lastRows = c, r
					_ = windows.ResizePseudoConsole(hPC, windows.Coord{X: int16(c), Y: int16(r)})
				}
			}
		}
	}(cols, rows)

	inFile := os.NewFile(uintptr(inWrite), "conpty-in")
	outFile := os.NewFile(uintptr(outRead), "conpty-out")
	defer func() {
		_ = inFile.Close()
		_ = outFile.Close()
	}()

	go func() {
		_, _ = io.Copy(inFile, in)
	}()

	outDone := make(chan struct{})
	go func() {
		defer close(outDone)
		_, _ = io.Copy(out, outFile)
	}()

	_, _ = windows.WaitForSingleObject(pi.Process, windows.INFINITE)
	var exitCode uint32
	_ = windows.GetExitCodeProcess(pi.Process, &exitCode)

	closePC()
	<-outDone

	return int(exitCode), nil
}

func buildUTF16EnvBlock(env []string) []uint16 {
	var block []uint16
	for _, entry := range env {
		block = append(block, utf16.Encode([]rune(entry))...)
		block = append(block, 0)
	}
	block = append(block, 0)
	return block
}
