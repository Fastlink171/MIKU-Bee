package main

import "fmt"

// Hotkey is a key plus Alt (1), Ctrl (2) and Shift (4).
type Hotkey struct {
	Key int `json:"key"`
	Mod int `json:"mod"`
}

var keyNames = map[int]string{0x08: "Backspace", 0x09: "Tab", 0x13: "Pause", 0x14: "Caps Lock", 0x20: "Space", 0x21: "Page Up", 0x22: "Page Down",
	0x23: "End", 0x24: "Home", 0x25: "Left", 0x26: "Up", 0x27: "Right", 0x28: "Down", 0x2C: "Print Screen", 0x2D: "Insert", 0x2E: "Delete",
	0x6A: "Num *", 0x6B: "Num +", 0x6D: "Num -", 0x6E: "Num .", 0x6F: "Num /", 0x90: "Num Lock", 0x91: "Scroll Lock",
	0xBA: ";", 0xBB: "=", 0xBC: ",", 0xBD: "-", 0xBE: ".", 0xBF: "/", 0xC0: "`", 0xDB: "[", 0xDC: "\\", 0xDD: "]", 0xDE: "'"}

func (k Hotkey) String() string {
	n := keyNames[k.Key]
	switch {
	case k.Key >= 0x70 && k.Key <= 0x87:
		n = fmt.Sprintf("F%d", k.Key-0x6F)
	case k.Key >= 0x60 && k.Key <= 0x69:
		n = fmt.Sprintf("Num %d", k.Key-0x60)
	case k.Key >= '0' && k.Key <= '9' || k.Key >= 'A' && k.Key <= 'Z':
		n = string(rune(k.Key))
	}
	if n == "" {
		n = fmt.Sprintf("Key %d", k.Key)
	}
	for _, m := range []struct {
		bit int
		s   string
	}{{4, "Shift+"}, {1, "Alt+"}, {2, "Ctrl+"}} {
		if k.Mod&m.bit != 0 {
			n = m.s + n
		}
	}
	return n
}

// refuse says why a key can't be a hotkey, or "" if it's fine. Letters, digits
// and the keys the bot presses itself only work together with Ctrl or Alt:
// alone they would go off while you type, or stop the bot by its own hand.
func (k Hotkey) refuse() string {
	if k.Mod&3 != 0 && k.Key != 0x1B && k.Key != 0x09 {
		return ""
	}
	switch k.Key {
	case 0x08, 0x09, 0x0D, 0x1B, 0x20, 0x21, 0x22, 0x25, 0x26, 0x27, 0x28:
	default:
		if k.Key < '0' || k.Key > 'Z' && k.Key < 0xBA || k.Key > 0xDE {
			return ""
		}
	}
	return k.String() + " is used for typing or by the macro. Add Ctrl or Alt, or pick another key"
}

// bind registers both hotkeys with Windows. It reports whether that worked.
func (u *UI) bind() bool {
	c := u.b.cfg()
	call(user32, "UnregisterHotKey", u.h, 1)
	call(user32, "UnregisterHotKey", u.h, 2)
	set := func(id uintptr, k Hotkey) bool {
		return call(user32, "RegisterHotKey", u.h, id, uintptr(k.Mod|0x4000), uintptr(k.Key)) != 0
	}
	ok := set(1, c.StartKey)
	if c.StopKey != c.StartKey { // one key for both starts and stops in turn
		ok = set(2, c.StopKey) && ok
	}
	return ok
}

// listen waits for the next key press: 1 for Start, 2 for Stop, 0 to give up.
func (u *UI) listen(which int) {
	u.asking, u.keyNote = which, ""
	if which == 0 {
		u.bind()
		return
	}
	// let go of the current ones, so they can be picked again
	call(user32, "UnregisterHotKey", u.h, 1)
	call(user32, "UnregisterHotKey", u.h, 2)
	call(user32, "SetFocus", u.h)
}

func (u *UI) heard(key int) {
	if key >= 0x10 && key <= 0x12 || key >= 0xA0 && key <= 0xA5 || key == 0x5B || key == 0x5C {
		return // Shift, Ctrl, Alt or Windows on its own: wait for the rest
	}
	if key == 0x1B {
		u.listen(0)
		return
	}
	k := Hotkey{Key: key}
	for vk, bit := range map[uintptr]int{0x12: 1, 0x11: 2, 0x10: 4} {
		if call(user32, "GetKeyState", vk)&0x8000 != 0 {
			k.Mod |= bit
		}
	}
	if why := k.refuse(); why != "" {
		u.keyNote = why
		return
	}
	old := u.b.cfg()
	which := u.asking
	u.b.edit(func(c *Config) {
		if which == 1 {
			c.StartKey = k
		} else {
			c.StopKey = k
		}
	})
	u.asking, u.keyNote = 0, ""
	if !u.bind() {
		u.keyNote = "Another program already uses " + k.String() + ", so I kept the old key"
		u.b.edit(func(c *Config) { c.StartKey, c.StopKey = old.StartKey, old.StopKey })
		u.bind()
	}
}
