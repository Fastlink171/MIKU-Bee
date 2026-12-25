package main

// Updates come from the GitHub repo. latest.json names the newest build and its
// fingerprint; anything that doesn't match that fingerprint is thrown away.

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

var version = "0.2.2"

// where updates live (tests point this at a local folder)
var updateBase = "https://raw.githubusercontent.com/Fastlink171/miku-bee/main/"

type Release struct {
	Version string `json:"version"`
	File    string `json:"file"`
	SHA256  string `json:"sha256"`
	Size    int64  `json:"size"`
	Notes   string `json:"notes"`
}

type Updater struct {
	mu    sync.Mutex
	next  *Release
	text  string
	busy  bool
	dirty func()
}

var web = &http.Client{Timeout: 5 * time.Minute}
var safeFile = regexp.MustCompile(`^MIKU-Bee-\d+\.\d+\.\d+\.exe$`)

func newer(a, b string) bool { // is version a newer than b?
	x, y := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < 3; i++ {
		p, q := 0, 0
		if i < len(x) {
			p, _ = strconv.Atoi(x[i])
		}
		if i < len(y) {
			q, _ = strconv.Atoi(y[i])
		}
		if p != q {
			return p > q
		}
	}
	return false
}

func fetch(name string, limit int64) ([]byte, error) {
	r, err := web.Get(updateBase + name)
	if err != nil {
		return nil, errors.New("couldn't reach GitHub")
	}
	defer r.Body.Close()
	if r.StatusCode != 200 {
		return nil, fmt.Errorf("GitHub answered %d", r.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, limit+1))
	if err != nil {
		return nil, errors.New("the download was cut off")
	}
	if int64(len(raw)) > limit {
		return nil, errors.New("the file is bigger than it should be")
	}
	return raw, nil
}

func (u *Updater) set(f func()) { u.mu.Lock(); f(); u.mu.Unlock(); u.dirty() }
func (u *Updater) state() (next *Release, text string, busy bool) {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.next, u.text, u.busy
}
func (u *Updater) begin(text string) bool {
	ok := false
	u.set(func() {
		if !u.busy {
			ok, u.busy, u.text = true, true, text
		}
	})
	return ok
}

func (u *Updater) check() {
	if !u.begin("Checking for updates") {
		return
	}
	raw, err := fetch("latest.json", 64<<10)
	var r Release
	if err == nil && json.Unmarshal(raw, &r) != nil {
		err = errors.New("the update list is damaged")
	}
	u.set(func() {
		u.busy = false
		switch {
		case err != nil:
			u.text = "Update check failed, " + err.Error()
		case newer(r.Version, version) && safeFile.MatchString(r.File) && len(r.SHA256) == 64:
			u.next, u.text = &r, "Version "+r.Version+" is ready"
		default:
			u.next, u.text = nil, "You're on the newest version"
		}
	})
}

// install swaps the app's own file for the new one. The old one stays until the
// new one has started, so a failed update never leaves you without the app.
func (u *Updater) install(restart func(exe string) error) {
	next, _, _ := u.state()
	if next == nil || !u.begin("Downloading "+next.Version) {
		return
	}
	err := func() error {
		raw, err := fetch(next.File, min(max(next.Size, 1), 100<<20))
		if err != nil {
			return err
		}
		sum := sha256.Sum256(raw)
		if !strings.EqualFold(hex.EncodeToString(sum[:]), next.SHA256) || len(raw) < 2 || raw[0] != 'M' || raw[1] != 'Z' {
			return errors.New("the download didn't match")
		}
		me, err := os.Executable()
		if err != nil {
			return err
		}
		fresh, old := me+".new", me+".old"
		if os.WriteFile(fresh, raw, 0o755) != nil {
			return errors.New("I can't write to " + filepath.Dir(me) + ". Move the app to a normal folder")
		}
		os.Remove(old)
		if os.Rename(me, old) != nil {
			os.Remove(fresh)
			return errors.New("Windows wouldn't let me replace the app")
		}
		if os.Rename(fresh, me) != nil {
			os.Rename(old, me)
			return errors.New("Windows wouldn't let me replace the app")
		}
		if err := restart(me); err != nil {
			os.Remove(me)
			os.Rename(old, me)
			return errors.New("the new version wouldn't start, so I kept this one")
		}
		return nil
	}()
	if err != nil {
		u.set(func() { u.busy, u.text = false, "Update failed, "+err.Error() })
	}
}

func relaunch(exe string) error { return exec.Command(exe, "--updated").Start() }

func cleanOld() {
	if me, err := os.Executable(); err == nil {
		for i := 0; i < 20; i++ {
			if err := os.Remove(me + ".old"); err == nil || os.IsNotExist(err) {
				return
			}
			time.Sleep(250 * time.Millisecond)
		}
	}
}
