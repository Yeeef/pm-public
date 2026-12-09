package install

import (
	"fmt"
)

// AntigravityHooksRel is the project-scoped hooks file Google Antigravity reads (CLI, Antigravity 2.0, IDE).
// Unlike .claude/settings.json and .codex/hooks.json (which nest events under a "hooks" key and wrap handlers in
// matcher groups), Antigravity's .agents/hooks.json maps top-level named hooks to their event configs, with
// SessionStart and Stop as flat arrays of handler objects. pm manages only its own top-level "pm" entry and leaves
// every other named hook untouched.
const AntigravityHooksRel = ".agents/hooks.json"

const antigravityHookName = "pm"

// antigravityHooks returns pm's events and commands for .agents/hooks.json, in the order pm writes them.
func antigravityHooks() entries {
	h := func(command string, timeout int) any {
		return obj("command", command, "type", "command", "timeout", timeout)
	}
	rules := func(timeout int) []any {
		var out []any
		for i := 1; i <= rulesCount(); i++ {
			out = append(out, h(fmt.Sprintf("pm prime --rules %d --hook-json", i), timeout))
		}
		return out
	}
	return entries{
		events: []string{"SessionStart", "Stop"},
		groups: map[string]func() *object{
			"SessionStart": func() *object {
				return obj("hooks", append(rules(30),
					h("pm prime --state --hook-json", 30),
					h("pm prime --request-rule --hook-json", 10)))
			},
			"Stop": func() *object {
				return obj("hooks", []any{
					h("pm hook owner-request --runtime antigravity || exit 1", 45),
					h("pm hook stop || exit 1", 10),
				})
			},
		},
	}
}

// antigravityPMObject builds the top-level "pm" object written into .agents/hooks.json.
func antigravityPMObject() *object {
	want := antigravityHooks()
	o := newObject()
	for _, e := range want.events {
		o.Set(e, groupHooks(want.groups[e]()))
	}
	return o
}

// loadAntigravityHooks parses .agents/hooks.json, refusing invalid JSON, a non-object root, a non-object "pm" entry,
// or (when layout is true) formatting that differs from pm's 2-space DumpJSON so user bytes stay untouched.
func loadAntigravityHooks(rel string, text *string, layout bool) (*object, error) {
	if text == nil {
		return newObject(), nil
	}
	v, err := parseJSON(*text)
	if err != nil {
		return nil, refuse("%s is not valid JSON (%s); fix it by hand and run pm init again", rel, err)
	}
	bad := refuse("%s: expected a JSON object mapping hook names to event configs; fix it by hand", rel)
	data, ok := v.(*object)
	if !ok {
		return nil, bad
	}
	if data.Has(antigravityHookName) {
		pmEntry, ok := data.Get(antigravityHookName).(*object)
		if !ok {
			return nil, bad
		}
		for _, e := range pmEntry.Keys {
			if e == "enabled" {
				continue
			}
			hs, ok := pmEntry.Get(e).([]any)
			if !ok {
				return nil, bad
			}
			for _, h := range hs {
				if _, ok := h.(*object); !ok {
					return nil, bad
				}
			}
		}
	}
	if layout && *text != DumpJSON(data) {
		return nil, refuse("%s is not laid out as pm writes JSON (2-space indent, one key per line), so adding "+
			"pm's hooks would change other lines; reformat it (python3 -m json.tool --indent 2) and run pm init again", rel)
	}
	return data, nil
}

func antigravityHooksPresent(rel string) func(*string) (bool, error) {
	want := antigravityHooks()
	return func(text *string) (bool, error) {
		data, err := loadAntigravityHooks(rel, text, false)
		if err != nil {
			return false, err
		}
		pmEntry, ok := data.Get(antigravityHookName).(*object)
		if !ok {
			return false, nil
		}
		wanted := map[string]map[string]bool{}
		for _, event := range want.events {
			wanted[event] = map[string]bool{}
			for _, h := range groupHooks(want.groups[event]()) {
				wanted[event][h.(*object).Get("command").(string)] = true //nolint:errcheck // pm's own hook
			}
		}
		have := map[string]map[string]bool{}
		for _, event := range pmEntry.Keys {
			if event == "enabled" {
				if enabled, ok := pmEntry.Get(event).(bool); ok && !enabled {
					return false, nil
				}
				continue
			}
			have[event] = map[string]bool{}
			for _, h := range pmEntry.Get(event).([]any) { //nolint:errcheck // loadAntigravityHooks checked list
				if !isPMHook(h) {
					continue
				}
				c := h.(*object).Get("command").(string) //nolint:errcheck // isPMHook checked both
				if !wanted[event][c] {
					return false, nil
				}
				have[event][c] = true
			}
		}
		for event, cs := range wanted {
			for c := range cs {
				if !have[event][c] {
					return false, nil
				}
			}
		}
		return true, nil
	}
}

func antigravityHooksApply(rel string) func(*string) (string, error) {
	return func(text *string) (string, error) {
		data, err := loadAntigravityHooks(rel, text, true)
		if err != nil {
			return "", err
		}
		data.Set(antigravityHookName, antigravityPMObject())
		return DumpJSON(data), nil
	}
}

func antigravityHooksPart(rel string) func(*string) (string, bool, error) {
	return func(text *string) (string, bool, error) {
		if text == nil {
			return "", false, nil
		}
		data, err := loadAntigravityHooks(rel, text, false)
		if err != nil {
			return "", false, err
		}
		pmEntry, ok := data.Get(antigravityHookName).(*object)
		if !ok {
			return "", false, nil
		}
		return canonical(pmEntry), len(pmEntry.Keys) > 0, nil
	}
}

func antigravityHooksRemove(rel string) func(string) (*string, error) {
	return func(text string) (*string, error) {
		data, err := loadAntigravityHooks(rel, &text, true)
		if err != nil {
			return nil, err
		}
		if !data.Has(antigravityHookName) {
			return &text, nil
		}
		data.Delete(antigravityHookName)
		if len(data.Keys) == 0 {
			return nil, nil
		}
		return ptr(DumpJSON(data)), nil
	}
}

func antigravityHooksPiece() Piece {
	rel := AntigravityHooksRel
	return Piece{
		Rel:     rel,
		Present: antigravityHooksPresent(rel),
		Apply:   antigravityHooksApply(rel),
		Part:    antigravityHooksPart(rel),
		Remove:  antigravityHooksRemove(rel),
		Mode:    0o644,
	}
}
