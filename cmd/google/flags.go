package main

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

type parsedArgs struct {
	values      map[string]string
	multiValues map[string][]string
	bools       map[string]bool
	positional  []string
}

func parseArgs(argv []string, valueFlags []string, boolFlags []string) (*parsedArgs, error) {
	values := make(map[string]string)
	bools := make(map[string]bool)
	valuesSet := toStringSet(valueFlags)
	boolsSet := toStringSet(boolFlags)
	out := &parsedArgs{values: values, multiValues: map[string][]string{}, bools: bools}
	for i := 0; i < len(argv); i++ {
		arg := argv[i]
		if arg == "--" {
			out.positional = append(out.positional, argv[i+1:]...)
			break
		}
		if !strings.HasPrefix(arg, "-") || arg == "-" {
			out.positional = append(out.positional, arg)
			continue
		}
		name := strings.TrimLeft(arg, "-")
		value := ""
		hasValue := false
		if idx := strings.Index(name, "="); idx >= 0 {
			value = name[idx+1:]
			name = name[:idx]
			hasValue = true
		}
		if name == "h" || name == "help" {
			bools["help"] = true
			continue
		}
		if boolsSet[name] {
			if hasValue {
				parsed, err := strconv.ParseBool(value)
				if err != nil {
					return nil, fmt.Errorf("--%s: %v", name, err)
				}
				bools[name] = parsed
			} else {
				bools[name] = true
			}
			continue
		}
		if !valuesSet[name] {
			return nil, fmt.Errorf("unknown flag --%s", name)
		}
		if !hasValue {
			i++
			if i >= len(argv) {
				return nil, fmt.Errorf("--%s needs a value", name)
			}
			value = argv[i]
		}
		values[name] = value
		out.multiValues[name] = append(out.multiValues[name], value)
	}
	return out, nil
}

func toStringSet(items []string) map[string]bool {
	set := make(map[string]bool, len(items))
	for _, item := range items {
		set[item] = true
	}
	return set
}

func (a *parsedArgs) stringFlag(name, def string) string {
	if value, ok := a.values[name]; ok {
		return value
	}
	return def
}

func (a *parsedArgs) stringSliceFlag(name string) []string {
	raws := a.multiValues[name]
	if len(raws) == 0 {
		if raw, ok := a.values[name]; ok {
			raws = []string{raw}
		} else {
			return nil
		}
	}
	out := []string{}
	for _, raw := range raws {
		for _, p := range strings.Split(raw, ",") {
			p = strings.TrimSpace(p)
			if p != "" {
				out = append(out, p)
			}
		}
	}
	return out
}

func (a *parsedArgs) boolFlag(name string, def bool) bool {
	if value, ok := a.bools[name]; ok {
		return value
	}
	return def
}

func (a *parsedArgs) intFlag(name string, def int) (int, error) {
	raw, ok := a.values[name]
	if !ok {
		return def, nil
	}
	value, err := strconv.Atoi(raw)
	if err != nil {
		return 0, fmt.Errorf("--%s must be an integer: %v", name, err)
	}
	return value, nil
}

func (a *parsedArgs) durationFlag(name string, def time.Duration) (time.Duration, error) {
	raw, ok := a.values[name]
	if !ok {
		return def, nil
	}
	value, err := time.ParseDuration(raw)
	if err != nil {
		return 0, fmt.Errorf("--%s must be a duration like 30s or 3m: %v", name, err)
	}
	return value, nil
}

func (a *parsedArgs) sizeFlag(name string, defW, defH int) (int, int, error) {
	raw, ok := a.values[name]
	if !ok {
		return defW, defH, nil
	}
	parts := strings.Split(raw, "x")
	if len(parts) != 2 {
		return 0, 0, fmt.Errorf("--%s must look like 64x64", name)
	}
	w, err := strconv.Atoi(parts[0])
	if err != nil {
		return 0, 0, fmt.Errorf("--%s width: %v", name, err)
	}
	h, err := strconv.Atoi(parts[1])
	if err != nil {
		return 0, 0, fmt.Errorf("--%s height: %v", name, err)
	}
	return w, h, nil
}
