package questions

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/ardanlabs/kronk/cmd/kronk/config/configfile"
	"github.com/ardanlabs/kronk/cmd/kronk/config/source"
	"github.com/ardanlabs/kronk/sdk/tools/models"
)

// Diff compares the answers with the existing entry. Hidden keys remain
// untouched unless an answer requires changing them.
func Diff(qs []Question, f source.Facts, a *Answers, existing map[string]any) ([]configfile.Change, error) {
	var out []configfile.Change

	for _, q := range qs {
		if !a.Applies(f, q) {
			continue
		}

		raw := a.Value(q.Key)
		if q.Kind == KindVars {
			vc, err := varChanges(raw, existing)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", q.Key, err)
			}
			out = append(out, vc...)
			continue
		}

		for _, key := range q.Keys() {
			// A separate answer takes precedence over a coupled default,
			// even when that answer already matches the file.
			if key != q.Key {
				if next, ok := a.ByKey[key]; ok && a.Applies(f, next) && a.Value(key) != "" {
					continue
				}
				if old, ok := existing[q.Key]; ok && raw != "" {
					v, err := q.parse(raw)
					if err != nil {
						return nil, fmt.Errorf("%s: %w", q.Key, err)
					}
					if _, had := existing[key]; !had && sameValue(old, v) {
						continue
					}
				}
			}

			old, had := existing[key]

			if q.Secret && raw == ClearSecretValue {
				if had {
					out = append(out, configfile.Change{Key: key, Old: old, Del: true})
				}
				continue
			}

			if raw == "" {
				if q.sameAs != "" {
					continue
				}
				if had && !q.isSame(old) && !q.Secret {
					out = append(out, configfile.Change{Key: key, Old: old, Del: true})
				}
				continue
			}

			v, err := q.parse(raw)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", key, err)
			}

			if had && sameValue(old, v) {
				continue
			}
			out = append(out, configfile.Change{Key: key, Old: old, New: v})
		}
	}

	out = fixContext(f, a, existing, out)

	// Disabling the GPU cache hides its host budget. Don't leave an orphaned
	// host cache in the file when editing an existing configuration.
	if old, had := existing["moe.cache-host-size"]; had && slices.ContainsFunc(out, func(c configfile.Change) bool {
		return c.Key == "moe.cache-size" && (c.Del || c.New == 0)
	}) {
		out = append(out, configfile.Change{Key: "moe.cache-host-size", Old: old, Del: true})
	}

	if q, ok := a.ByKey["speculation"]; ok && a.Applies(f, q) {
		spec := a.Value(q.Key)
		switch {
		case classicDraft(f, a):
			// Auto also runs classic when a separate draft is configured.
			out = setChange(out, existing, "nseq-max", 1)
		case spec == "mtp" || spec == "dspark" || spec == "dflash2":
			// Only the separate ID conflicts. The proposal count still applies.
			const key = "draft-model.model-id"
			if old, had := existing[key]; had {
				out = append(out, configfile.Change{Key: key, Old: old, Del: true})
			}
		}
	}

	return lastPerKey(out), nil
}

// lastPerKey keeps the last change to each key, where two questions write
// the same key: value precision after key precision, or a fix after an
// answer.
func lastPerKey(changes []configfile.Change) []configfile.Change {
	var out []configfile.Change
	for i, c := range changes {
		later := slices.ContainsFunc(changes[i+1:], func(n configfile.Change) bool { return n.Key == c.Key })
		if !later {
			out = append(out, c)
		}
	}
	return out
}

// Apply returns the flattened entry after the changes.
func Apply(existing map[string]any, changes []configfile.Change) map[string]any {
	out := maps.Clone(existing)
	if out == nil {
		out = map[string]any{}
	}

	// A change replaces the whole value at its key, so flattened keys under
	// it (a map value spread over key.<sub>) go too.
	for _, c := range changes {
		for k := range out {
			if strings.HasPrefix(k, c.Key+".") {
				delete(out, k)
			}
		}
		if c.Del {
			delete(out, c.Key)
			continue
		}
		out[c.Key] = c.New
	}

	return out
}

// ToModelConfig decodes a flattened entry with the SDK's own YAML tags, so
// an unknown key or a bad enum value is an error here and not at server
// startup.
func ToModelConfig(flat map[string]any) (models.ModelConfig, error) {
	var mc models.ModelConfig
	if err := configfile.DecodeStrict(flat, &mc); err != nil {
		return models.ModelConfig{}, fmt.Errorf("invalid model config: %w", err)
	}
	return mc, nil
}

// sameValue reports whether a and b are written the same way in the file.
func sameValue(a, b any) bool {
	return configfile.InlineYAML(a) == configfile.InlineYAML(b)
}
