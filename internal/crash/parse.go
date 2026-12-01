package crash

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// Info is what Parse reads from a Crash.txt.
type Info struct {
	// Summary is the crash handler's summary: the exception's name, such as
	// ACCESS_VIOLATION, or the game's own error.
	Summary string
	// Frames are the crashing thread's stack, top first, as Module+0xoffset
	// where the module is known, else the absolute address.
	Frames []string
	// Addresses are the same frames as absolute addresses (0x00666F1C).
	Addresses []string
	// Registers is the registers on one line: "eax=0x00000040 ebx=...".
	Registers string
}

// Game.exe 1.14d is linked at 0x00400000 without relocations, so an address
// in its image is Game.exe even when the crawl doesn't name the module.
const (
	gameBase = 0x00400000
	gameSize = 0x005ba000
)

// maxFrames is how many frames a report keeps.
const maxFrames = 32

var (
	// DBG-ADDR<00666F1C>("Game.exe") (args): a frame without symbols, the
	// module often empty.
	dbgAddr = regexp.MustCompile(`DBG-ADDR<([0-9A-Fa-f]{1,16})>\("([^"]*)"\)`)
	// 00666F1C Game.exe   Function+12: a frame with symbols.
	symFrame = regexp.MustCompile(`^\s*([0-9A-Fa-f]{8,16})\s+([A-Za-z0-9_.\-]+\.(?:exe|dll|EXE|DLL))\b`)
	// DBG-MODULE<6F800000 000AC000 "D2GL.dll" "C:\...\D2GL.dll" ...>
	dbgModule = regexp.MustCompile(`DBG-MODULE<([0-9A-Fa-f]{1,16}) ([0-9A-Fa-f]{1,8}) "([^"]*)" "([^"]*)"`)
	// Base:6F800000h  Size:  AC000h  Name:D2GL.dll  Path:...
	baseModule = regexp.MustCompile(`Base:([0-9A-Fa-f]{1,16})h\s+Size:\s*([0-9A-Fa-f]{1,8})h\s+Name:(\S+)`)
	// EAX:0x00000040, as the handler prints each register.
	register = regexp.MustCompile(`\b([A-Z]{2,4}[0-9]?):0x([0-9A-Fa-f]{8})\b`)
)

type module struct {
	name       string
	base, size uint64
}

// Parse reads the summary, the crashing thread's stack and the registers
// from the text of a Crash.txt. Anything it can't find is left empty.
func Parse(text string) *Info {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	info := &Info{Summary: block(text, "<Inspector.Summary:>", "<:Inspector.Summary>")}

	mods := modules(text)

	// The crashing thread's stack is the Assertion block; without one, the
	// first frames in the file.
	stack := block(text, "<Inspector.Assertion:>", "<:Inspector.Assertion>")
	if stack == "" {
		stack = text
		if i := strings.Index(stack, "Threads:"); i >= 0 {
			stack = stack[:i]
		}
	}
	for _, line := range strings.Split(stack, "\n") {
		addr, mod, ok := frameOf(line)
		if !ok {
			continue
		}
		info.Addresses = append(info.Addresses, fmt.Sprintf("0x%08X", addr))
		info.Frames = append(info.Frames, name(addr, mod, mods))
		if len(info.Frames) == maxFrames {
			break
		}
	}

	regs := text
	if i := strings.Index(regs, "Registers:"); i >= 0 {
		regs = regs[i+len("Registers:"):]
		if j := strings.Index(regs, "Threads:"); j >= 0 {
			regs = regs[:j]
		}
		var parts []string
		seen := map[string]bool{}
		for _, m := range register.FindAllStringSubmatch(regs, -1) {
			r := strings.ToLower(m[1])
			if seen[r] || len(parts) >= 24 {
				continue
			}
			seen[r] = true
			parts = append(parts, r+"=0x"+strings.ToLower(m[2]))
		}
		info.Registers = strings.Join(parts, " ")
	}

	return info
}

// Fault is the report's one-line fault: the summary, at the top frame.
func (i *Info) Fault() string {
	s := oneLine(i.Summary, 240)
	if s == "" {
		return ""
	}
	where := ""
	if len(i.Frames) > 0 {
		where = " at " + i.Frames[0]
	}
	if exc := exceptionName(s); exc != "" {
		// "access violation at Game.exe+0x266f1c (what Windows said)".
		return exc + where + strings.TrimPrefix(s, strings.Fields(s)[0])
	}
	if where != "" && !strings.Contains(s, i.Frames[0]) {
		s += where
	}
	return s
}

// exceptionName is the words for the crash handler's exception names, such
// as ACCESS_VIOLATION, so a fault reads "access violation at ...".
func exceptionName(s string) string {
	first := strings.Fields(s)[0]
	switch first {
	case "ACCESS_VIOLATION", "DATATYPE_MISALIGNMENT", "BREAKPOINT", "SINGLE_STEP", "ARRAY_BOUNDS_EXCEEDED",
		"FLT_DENORMAL_OPERAND", "FLT_DIVIDE_BY_ZERO", "FLT_INEXACT_RESULT", "FLT_INVALID_OPERATION",
		"FLT_OVERFLOW", "FLT_STACK_CHECK", "FLT_UNDERFLOW", "INT_DIVIDE_BY_ZERO", "INT_OVERFLOW",
		"PRIV_INSTRUCTION", "IN_PAGE_ERROR", "ILLEGAL_INSTRUCTION", "NONCONTINUABLE_EXCEPTION",
		"STACK_OVERFLOW", "INVALID_DISPOSITION", "GUARD_PAGE", "INVALID_HANDLE":
		return strings.ToLower(strings.ReplaceAll(first, "_", " "))
	}
	return ""
}

// block is the text between open and close, trimmed.
func block(text, open, close string) string {
	i := strings.Index(text, open)
	if i < 0 {
		return ""
	}
	rest := text[i+len(open):]
	if j := strings.Index(rest, close); j >= 0 {
		rest = rest[:j]
	}
	return strings.TrimSpace(rest)
}

// frameOf reads a stack line's address and the module it names, if any.
func frameOf(line string) (uint64, string, bool) {
	if m := dbgAddr.FindStringSubmatch(line); m != nil {
		addr, err := strconv.ParseUint(m[1], 16, 64)
		return addr, baseOf(m[2]), err == nil
	}
	if m := symFrame.FindStringSubmatch(line); m != nil {
		addr, err := strconv.ParseUint(m[1], 16, 64)
		return addr, m[2], err == nil
	}
	return 0, "", false
}

// baseOf is the file name of a module path in Windows or Unix form.
func baseOf(p string) string {
	if i := strings.LastIndexAny(p, `\/`); i >= 0 {
		return p[i+1:]
	}
	return p
}

// modules are the loaded modules the crash handler listed.
func modules(text string) []module {
	var out []module
	add := func(base, size, name string) {
		b, err1 := strconv.ParseUint(base, 16, 64)
		s, err2 := strconv.ParseUint(size, 16, 64)
		if err1 != nil || err2 != nil || name == "" {
			return
		}
		out = append(out, module{name: baseOf(name), base: b, size: s})
	}
	for _, m := range dbgModule.FindAllStringSubmatch(text, -1) {
		n := m[3]
		if n == "" {
			n = m[4]
		}
		add(m[1], m[2], n)
	}
	for _, m := range baseModule.FindAllStringSubmatch(text, -1) {
		add(m[1], m[2], m[3])
	}
	return out
}

// name is a frame as Module+0xoffset: by the module the line named and its
// base, or the module whose image holds the address. Game.exe's image is
// known without the list. An address in no known module stays absolute.
func name(addr uint64, mod string, mods []module) string {
	for _, m := range mods {
		if mod != "" && !strings.EqualFold(m.name, mod) {
			continue
		}
		if addr >= m.base && addr-m.base < m.size {
			return fmt.Sprintf("%s+0x%x", m.name, addr-m.base)
		}
	}
	if (mod == "" || strings.EqualFold(mod, "Game.exe")) && addr >= gameBase && addr-gameBase < gameSize {
		return fmt.Sprintf("Game.exe+0x%x", addr-gameBase)
	}
	return fmt.Sprintf("0x%08x", addr)
}

// errorLine matches the lines a game's log holds for a fatal error.
var errorLine = regexp.MustCompile(`(?i)(unhandled exception|unrecoverable internal error|failed at |assertion|access violation|fatal)`)

// logFault is the last fatal-looking line in the game's log, without its
// time, for a crash with no summary of its own.
func logFault(files map[string]string) string {
	var names []string
	for n := range files {
		if isD2Log(baseOf(n)) {
			names = append(names, n)
		}
	}
	for _, n := range names {
		lines := strings.Split(files[n], "\n")
		for i := len(lines) - 1; i >= 0; i-- {
			l := strings.TrimSpace(lines[i])
			if !errorLine.MatchString(l) {
				continue
			}
			// "12:34:56.789    text": drop the time.
			if f := strings.Fields(l); len(f) > 1 && strings.Count(f[0], ":") == 2 {
				l = strings.TrimSpace(strings.TrimPrefix(l, f[0]))
			}
			return l
		}
	}
	return ""
}
