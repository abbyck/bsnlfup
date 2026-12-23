package main

import (
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

// terminal is a pseudo-terminal: the program gets tty, and the test types on
// the other end and sees what a user would see.
type terminal struct {
	tty, ptmx *os.File
	mu        sync.Mutex
	screen    strings.Builder
}

func newTerminal(t *testing.T) *terminal {
	t.Helper()
	ptmx, err := os.OpenFile("/dev/ptmx", os.O_RDWR|unix.O_NOCTTY, 0)
	if err != nil {
		t.Skip("no pseudo-terminals here:", err)
	}
	fd := int(ptmx.Fd())
	if err := unix.IoctlSetPointerInt(fd, unix.TIOCSPTLCK, 0); err != nil {
		t.Fatal(err)
	}
	n, err := unix.IoctlGetInt(fd, unix.TIOCGPTN)
	if err != nil {
		t.Fatal(err)
	}
	tty, err := os.OpenFile(fmt.Sprintf("/dev/pts/%d", n), os.O_RDWR|unix.O_NOCTTY, 0)
	if err != nil {
		t.Fatal(err)
	}
	term := &terminal{tty: tty, ptmx: ptmx}
	done := make(chan struct{})
	go func() {
		defer close(done)
		buf := make([]byte, 1024)
		for {
			n, err := ptmx.Read(buf)
			term.mu.Lock()
			term.screen.Write(buf[:n])
			term.mu.Unlock()
			if err != nil {
				return
			}
		}
	}()
	t.Cleanup(func() {
		tty.Close() // ends the reader
		<-done
		ptmx.Close()
	})
	return term
}

func (x *terminal) text() string {
	x.mu.Lock()
	defer x.mu.Unlock()
	return x.screen.String()
}

// answer waits for each prompt and types the reply that follows it.
func (x *terminal) answer(t *testing.T, promptsAndReplies ...string) {
	go func() {
		for i := 0; i < len(promptsAndReplies); i += 2 {
			for deadline := time.Now().Add(10 * time.Second); !strings.Contains(x.text(), promptsAndReplies[i]); {
				if time.Now().After(deadline) {
					t.Errorf("no prompt %q; screen: %q", promptsAndReplies[i], x.text())
					x.ptmx.Write([]byte("\n\n")) // unblock the program
					return
				}
				time.Sleep(time.Millisecond)
			}
			if strings.HasPrefix(promptsAndReplies[i], "Password") {
				x.waitNoEcho()
			}
			io.WriteString(x.ptmx, promptsAndReplies[i+1])
		}
	}()
}

// waitNoEcho waits until the program has turned echo off, as a person's
// typing speed would.
func (x *terminal) waitNoEcho() {
	for range 5000 {
		if s, err := unix.IoctlGetTermios(int(x.ptmx.Fd()), unix.TCGETS); err != nil || s.Lflag&unix.ECHO == 0 {
			return
		}
		time.Sleep(time.Millisecond)
	}
}
