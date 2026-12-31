// A fake sesshin for tests: list and update, over the sessions in
// $FAKE_SESSHIN_DIR/sessions.json. It appends each call's arguments to
// $FAKE_SESSHIN_DIR/calls. "self" is the session $FAKE_SESSHIN_SELF names.
//
// $FAKE_SESSHIN_DIR/mode makes it misbehave: slow (sleeps a minute), big (adds
// a megabyte of unknown field to list), garbage (prints something other than
// JSON), fail (an internal error), crash (exits 7 with no output).
//
// A session's "_file" (missing, unusable, other-format or pending) makes update
// fail as it does when a session has no sesshin.json it can change.
package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type object = map[string]any

func main() {
	dir := os.Getenv("FAKE_SESSHIN_DIR")
	if dir == "" {
		fail("internal", "FAKE_SESSHIN_DIR isn't set", object{})
	}
	record(dir)

	mode, _ := os.ReadFile(filepath.Join(dir, "mode"))
	switch string(mode) {
	case "slow":
		time.Sleep(time.Minute)
	case "garbage":
		fmt.Println("this isn't JSON")
		return
	case "fail":
		fail("internal", "the fake was told to fail", object{})
	case "crash":
		os.Exit(7)
	}

	file := filepath.Join(dir, "sessions.json")
	data, err := os.ReadFile(file)
	if err != nil {
		fail("io", err.Error(), object{})
	}
	var sessions []object
	if err := decode(data, &sessions); err != nil {
		fail("io", err.Error(), object{})
	}

	if len(os.Args) < 2 {
		usage("no command")
	}
	switch os.Args[1] {
	case "list":
		list(sessions, os.Args[2:], string(mode) == "big")
	case "update":
		update(file, sessions, os.Args[2:])
	default:
		usage("the fake doesn't know " + os.Args[1])
	}
}

func list(sessions []object, args []string, big bool) {
	liveness, headless, fields := "live", false, []string(nil)
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--liveness":
			i++
			liveness = args[i]
		case "--include-headless":
			headless = true
		case "--fields":
			i++
			fields = append([]string{"id", "session_id"}, strings.Split(args[i], ",")...)
		default:
			usage("the fake doesn't know " + args[i])
		}
	}
	found := []object{}
	for _, s := range sessions {
		if s["headless"] == true && !headless {
			continue
		}
		ended := s["liveness"] == "ended"
		if liveness == "live" && ended || liveness == "ended" && !ended {
			continue
		}
		if fields != nil {
			picked := object{}
			for _, f := range fields {
				picked[f] = s[f]
			}
			s = picked
		}
		found = append(found, s)
	}
	result := object{"sessions": found, "total": len(found), "truncated": false}
	if big {
		result["padding"] = strings.Repeat("x", 1<<20)
	}
	succeed(result)
}

func update(file string, sessions []object, args []string) {
	if len(args) != 3 || args[1] != "--extra-merge" {
		usage("the fake only takes: update <session> --extra-merge <object>")
	}
	selector := args[0]
	if selector == "self" {
		if selector = os.Getenv("FAKE_SESSHIN_SELF"); selector == "" {
			fail("not-found", "this isn't running in a session", object{"selectors": []string{"self"}})
		}
	}
	var merge object
	if err := decode([]byte(args[2]), &merge); err != nil {
		fail("invalid-input", err.Error(), object{})
	}
	for _, s := range sessions {
		id, _ := s["id"].(json.Number)
		if id.String() != selector && s["session_id"] != selector && s["job"] != selector {
			continue
		}
		if why, ok := s["_file"].(string); ok {
			fail("conflict", "the session has no sesshin.json it can change ("+why+")",
				object{"rule": "no-sesshin-file", "file": why, "sessions": []object{s}})
		}
		extra, _ := s["extra"].(object)
		if extra == nil {
			extra = object{}
		}
		for k, v := range merge {
			extra[k] = v
		}
		s["extra"] = extra
		data, _ := json.Marshal(sessions)
		if err := os.WriteFile(file, data, 0o644); err != nil {
			fail("io", err.Error(), object{})
		}
		succeed(object{"session": s, "changed": []string{"extra"}})
		return
	}
	fail("not-found", "no session matches "+args[0], object{"selectors": []string{args[0]}})
}

// decode keeps numbers as written, as sesshin does.
func decode(data []byte, into any) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	return dec.Decode(into)
}

func record(dir string) {
	line, _ := json.Marshal(os.Args[1:])
	f, err := os.OpenFile(filepath.Join(dir, "calls"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		panic(err)
	}
	f.Write(append(line, '\n'))
	f.Close()
}

func succeed(result object) {
	json.NewEncoder(os.Stdout).Encode(object{"ok": true, "result": result, "warnings": []any{}})
}

func usage(message string) { exit(2, "usage", message, object{}) }

func fail(kind, message string, details object) { exit(1, kind, message, details) }

func exit(code int, kind, message string, details object) {
	json.NewEncoder(os.Stdout).Encode(object{
		"ok":       false,
		"error":    object{"kind": kind, "message": message, "details": details},
		"warnings": []any{},
	})
	os.Exit(code)
}
