// Command timing stands in for a program on the PATH, runs the real one and writes when it ran and
// for how long. As "timing run PROGRAM ARGS" it runs a program and writes when each line of its answer came.
package main

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

func write(line string) {
	f, err := os.OpenFile(os.Getenv("TIMING_LOG"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err == nil {
		fmt.Fprintln(f, line)
		f.Close()
	}
}

func since() float64 {
	var began int64
	fmt.Sscan(os.Getenv("TIMING_BEGAN"), &began)
	return float64(time.Now().UnixMilli()-began) / 1000
}

func code(err error) int {
	if exit, ok := err.(*exec.ExitError); ok {
		return exit.ExitCode()
	}
	if err != nil {
		return 1
	}
	return 0
}

func main() {
	name := strings.TrimSuffix(strings.ToLower(filepath.Base(os.Args[0])), ".exe")
	if name != "timing" {
		at := since()
		cmd := exec.Command(os.Getenv("REAL_"+strings.ToUpper(strings.ReplaceAll(name, "-", "_"))), os.Args[1:]...)
		cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
		err := cmd.Run()
		write(fmt.Sprintf("%7.2f  %5.2f s  exit %d  %s %s", at, since()-at, code(err), name, strings.Join(os.Args[1:], " ")))
		os.Exit(code(err))
	}
	os.Setenv("TIMING_BEGAN", fmt.Sprint(time.Now().UnixMilli()))
	cmd := exec.Command(os.Args[2], os.Args[3:]...)
	out, _ := cmd.StdoutPipe()
	errs, _ := cmd.StderrPipe()
	if err := cmd.Start(); err != nil {
		fmt.Println(err)
		os.Exit(1)
	}
	var both sync.WaitGroup
	read := func(kind string, from io.Reader) {
		defer both.Done()
		lines, last, more := bufio.NewReaderSize(from, 1<<20), "", 0
		for {
			line, err := lines.ReadString('\n')
			if line = strings.TrimSpace(line); line != "" {
				start := line[:min(len(line), 60)]
				if i := strings.Index(line, `"event":"`); i >= 0 {
					start = line[i:min(len(line), i+70)]
				}
				if key := strings.SplitN(start, ",", 2)[0]; key == last {
					more++
				} else {
					write(fmt.Sprintf("%7.2f  %s (%d like the one before) %s", since(), kind, more, start))
					last, more = key, 0
				}
			}
			if err != nil {
				return
			}
		}
	}
	both.Add(2)
	go read("answer", out)
	go read("event ", errs)
	both.Wait()
	err := cmd.Wait()
	write(fmt.Sprintf("%7.2f  the end, exit %d", since(), code(err)))
}
