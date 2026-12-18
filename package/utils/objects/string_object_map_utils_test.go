package objectsUtils

import (
	"reflect"
	"sort"
	"testing"
	"time"

	jsonUtils "github.com/thesahibnanda-cheq/claude-remote-control/package/utils/json"
	yamlUtils "github.com/thesahibnanda-cheq/claude-remote-control/package/utils/yaml"
)

type document struct {
	Name string          `json:"name" yaml:"name"`
	Meta StringObjectMap `json:"meta" yaml:"meta"`
}

type custom struct {
	Name string
}

func mapOf(values map[string]any) StringObjectMap {
	return NewStringObjectMapWithValues(values)
}

func assertMap(t *testing.T, got StringObjectMap, want map[string]any) {
	t.Helper()
	if !reflect.DeepEqual(got.ToMap(), want) {
		t.Errorf("got %v, want %v", got.ToMap(), want)
	}
}

func checkGetter[T any](t *testing.T, all StringObjectMap, own string, get func(string) (T, bool), want T) {
	t.Helper()
	t.Run(own, func(t *testing.T) {
		got, ok := get(own)
		if !ok || !reflect.DeepEqual(got, want) {
			t.Errorf("got %v, %v, want %v, true", got, ok, want)
		}
		var zero T
		for _, key := range append(all.Keys(), "missing") {
			if key == own {
				continue
			}
			if got, ok := get(key); ok || !reflect.DeepEqual(got, zero) {
				t.Errorf("key %q: got %v, %v, want zero value, false", key, got, ok)
			}
		}
	})
}

func TestTypedGetters(t *testing.T) {
	now := time.Date(2026, 12, 17, 10, 30, 0, 0, time.UTC)
	m := mapOf(map[string]any{
		"nil":         nil,
		"string":      "text",
		"bool":        true,
		"int":         int(-1),
		"int8":        int8(-8),
		"int16":       int16(-16),
		"int32":       int32(-32),
		"int64":       int64(-64),
		"uint":        uint(1),
		"uint8":       uint8(8),
		"uint16":      uint16(16),
		"uint32":      uint32(32),
		"uint64":      uint64(64),
		"float32":     float32(1.5),
		"float64":     float64(2.5),
		"complex64":   complex64(complex(1, 2)),
		"complex128":  complex(3, 4),
		"bytes":       []byte("raw"),
		"stringSlice": []string{"a", "b"},
		"slice":       []any{"a", 1},
		"map":         map[string]any{"a": 1},
		"time":        now,
		"duration":    3 * time.Second,
		"custom":      custom{Name: "Asha"},
	})

	checkGetter(t, m, "string", m.String, "text")
	checkGetter(t, m, "bool", m.Bool, true)
	checkGetter(t, m, "int", m.Int, -1)
	checkGetter(t, m, "int8", m.Int8, -8)
	checkGetter(t, m, "int16", m.Int16, -16)
	checkGetter(t, m, "int32", m.Int32, -32)
	checkGetter(t, m, "int64", m.Int64, -64)
	checkGetter(t, m, "uint", m.Uint, 1)
	checkGetter(t, m, "uint8", m.Uint8, 8)
	checkGetter(t, m, "uint16", m.Uint16, 16)
	checkGetter(t, m, "uint32", m.Uint32, 32)
	checkGetter(t, m, "uint64", m.Uint64, 64)
	checkGetter(t, m, "float32", m.Float32, 1.5)
	checkGetter(t, m, "float64", m.Float64, 2.5)
	checkGetter(t, m, "complex64", m.Complex64, complex(1, 2))
	checkGetter(t, m, "complex128", m.Complex128, complex(3, 4))
	checkGetter(t, m, "bytes", m.Bytes, []byte("raw"))
	checkGetter(t, m, "stringSlice", m.StringSlice, []string{"a", "b"})
	checkGetter(t, m, "slice", m.Slice, []any{"a", 1})
	checkGetter(t, m, "map", m.Map, map[string]any{"a": 1})
	checkGetter(t, m, "time", m.Time, now)
	checkGetter(t, m, "duration", m.Duration, 3*time.Second)
	checkGetter(t, m, "custom", func(key string) (custom, bool) {
		return GetAsFromStringObjectMap[custom](m, key)
	}, custom{Name: "Asha"})
}

func TestBasicOperations(t *testing.T) {
	m := NewStringObjectMap()
	if !m.IsEmpty() || m.Len() != 0 {
		t.Fatalf("new map should be empty, got length %d", m.Len())
	}

	m.Set("a", 1)
	m.Set("a", 2)
	m.Set("b", nil)
	assertMap(t, m, map[string]any{"a": 2, "b": nil})
	if m.IsEmpty() || m.Len() != 2 {
		t.Errorf("got length %d, want 2", m.Len())
	}

	if got, ok := m.Get("b"); !ok || got != nil {
		t.Errorf("stored nil: got %v, %v, want nil, true", got, ok)
	}
	if got, ok := m.Get("missing"); ok || got != nil {
		t.Errorf("missing key: got %v, %v, want nil, false", got, ok)
	}
	if !m.Has("b") || m.Has("missing") {
		t.Error("Has should be true for a stored nil and false for a missing key")
	}

	m.Delete("b")
	m.Delete("missing")
	assertMap(t, m, map[string]any{"a": 2})

	m.Clear()
	assertMap(t, m, map[string]any{})
}

func TestKeysAndValues(t *testing.T) {
	m := mapOf(map[string]any{"a": "1", "b": "2"})

	keys := m.Keys()
	sort.Strings(keys)
	if want := []string{"a", "b"}; !reflect.DeepEqual(keys, want) {
		t.Errorf("got keys %v, want %v", keys, want)
	}

	values := m.Values()
	sort.Slice(values, func(i, j int) bool { return values[i].(string) < values[j].(string) })
	if want := []any{"1", "2"}; !reflect.DeepEqual(values, want) {
		t.Errorf("got values %v, want %v", values, want)
	}
}

func TestCopiesAreIndependent(t *testing.T) {
	m := mapOf(map[string]any{"a": 1})

	clone := m.Clone()
	clone.Set("b", 2)
	plain := m.ToMap()
	plain["c"] = 3

	assertMap(t, m, map[string]any{"a": 1})
	assertMap(t, clone, map[string]any{"a": 1, "b": 2})
}

func TestSetOperations(t *testing.T) {
	left := mapOf(map[string]any{"a": 1, "shared": "left"})
	right := mapOf(map[string]any{"b": 2, "shared": "right"})

	tests := []struct {
		name string
		got  StringObjectMap
		want map[string]any
	}{
		{"union keeps the other value", left.Union(right), map[string]any{"a": 1, "b": 2, "shared": "right"}},
		{"intersection keeps own value", left.Intersection(right), map[string]any{"shared": "left"}},
		{"difference", left.Difference(right), map[string]any{"a": 1}},
		{"symmetric difference", left.SymmetricDifference(right), map[string]any{"a": 1, "b": 2}},
		{"pick skips missing keys", left.Pick("a", "missing"), map[string]any{"a": 1}},
		{"pick nothing", left.Pick(), map[string]any{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assertMap(t, tt.got, tt.want)
		})
	}

	assertMap(t, left, map[string]any{"a": 1, "shared": "left"})
	assertMap(t, right, map[string]any{"b": 2, "shared": "right"})
}

func TestComparisons(t *testing.T) {
	tests := []struct {
		name         string
		left, right  map[string]any
		wantEqual    bool
		wantSubset   bool
		wantSuperset bool
		wantDisjoint bool
	}{
		{"same", map[string]any{"a": 1}, map[string]any{"a": 1}, true, true, true, false},
		{"both empty", nil, nil, true, true, true, true},
		{"empty and filled", nil, map[string]any{"a": 1}, false, true, false, true},
		{"smaller", map[string]any{"a": []any{1}}, map[string]any{"a": []any{1}, "b": 2}, false, true, false, false},
		{"larger", map[string]any{"a": 1, "b": 2}, map[string]any{"a": 1}, false, false, true, false},
		{"same key other value", map[string]any{"a": 1}, map[string]any{"a": 2}, false, false, false, false},
		{"same key other type", map[string]any{"a": 1}, map[string]any{"a": int64(1)}, false, false, false, false},
		{"stored nil is not missing", map[string]any{"a": nil}, map[string]any{"b": 1}, false, false, false, true},
		{"partial overlap", map[string]any{"a": 1, "b": 2}, map[string]any{"b": 2, "c": 3}, false, false, false, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			left, right := mapOf(tt.left), mapOf(tt.right)
			if got := left.Equal(right); got != tt.wantEqual {
				t.Errorf("Equal: got %v, want %v", got, tt.wantEqual)
			}
			if got := left.IsSubset(right); got != tt.wantSubset {
				t.Errorf("IsSubset: got %v, want %v", got, tt.wantSubset)
			}
			if got := left.IsSuperset(right); got != tt.wantSuperset {
				t.Errorf("IsSuperset: got %v, want %v", got, tt.wantSuperset)
			}
			if got := left.IsDisjoint(right); got != tt.wantDisjoint {
				t.Errorf("IsDisjoint: got %v, want %v", got, tt.wantDisjoint)
			}
		})
	}
}

func TestEqual_NestedValues(t *testing.T) {
	build := func(last int) StringObjectMap {
		return NewStringObjectMapWithValues(map[string]any{
			"list": []any{1, last},
			"map":  map[string]any{"a": []string{"x"}},
		})
	}
	if !build(2).Equal(build(2)) {
		t.Error("maps with the same nested values should be equal")
	}
	if build(2).Equal(build(3)) {
		t.Error("maps with different nested values should not be equal")
	}
}

func TestNewStringObjectMapWithValues_NilIsWritable(t *testing.T) {
	m := NewStringObjectMapWithValues(nil)
	m.Set("a", 1)
	if got, ok := m.Int("a"); !ok || got != 1 {
		t.Errorf("got %v, %v, want 1, true", got, ok)
	}
}

func TestNewStringObjectMapWithValues_DoesNotShareInput(t *testing.T) {
	input := map[string]any{"a": 1}
	m := NewStringObjectMapWithValues(input)
	input["b"] = 2
	m.Set("c", 3)
	if m.Has("b") {
		t.Error("changing the input changed the map")
	}
	if _, exists := input["c"]; exists {
		t.Error("changing the map changed the input")
	}
}

func TestSet_OnZeroValue(t *testing.T) {
	var m StringObjectMap
	m.Set("a", 1)
	assertMap(t, m, map[string]any{"a": 1})
}

func TestJSON_Marshal(t *testing.T) {
	tests := []struct {
		name string
		got  func() (string, error)
		want string
	}{
		{"filled", func() (string, error) {
			return jsonUtils.FromObjectToString(mapOf(map[string]any{"a": []any{1, "x", nil}}))
		}, `{"a":[1,"x",null]}`},
		{"pointer", func() (string, error) {
			m := mapOf(map[string]any{"a": true})
			return jsonUtils.FromObjectToString(&m)
		}, `{"a":true}`},
		{"empty", func() (string, error) {
			return jsonUtils.FromObjectToString(NewStringObjectMap())
		}, `{}`},
		{"zero value", func() (string, error) {
			return jsonUtils.FromObjectToString(StringObjectMap{})
		}, `{}`},
		{"struct field", func() (string, error) {
			return jsonUtils.FromObjectToString(document{Name: "Asha", Meta: mapOf(map[string]any{"a": 1})})
		}, `{"name":"Asha","meta":{"a":1}}`},
		{"nested map", func() (string, error) {
			return jsonUtils.FromObjectToString(mapOf(map[string]any{"inner": mapOf(map[string]any{"a": "<b>"})}))
		}, `{"inner":{"a":"<b>"}}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := tt.got()
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tt.want {
				t.Errorf("got %s, want %s", got, tt.want)
			}
		})
	}

	t.Run("unsupported value", func(t *testing.T) {
		if got, err := jsonUtils.FromObjectToString(mapOf(map[string]any{"a": make(chan int)})); err == nil {
			t.Errorf("expected an error, got %s", got)
		}
	})
}

func TestYAML_Marshal(t *testing.T) {
	tests := []struct {
		name string
		got  func() (string, error)
		want string
	}{
		{"filled", func() (string, error) {
			return yamlUtils.FromObjectToString(mapOf(map[string]any{"a": []any{1, "x"}}))
		}, "a:\n- 1\n- x\n"},
		{"empty", func() (string, error) {
			return yamlUtils.FromObjectToString(NewStringObjectMap())
		}, "{}\n"},
		{"zero value", func() (string, error) {
			return yamlUtils.FromObjectToString(StringObjectMap{})
		}, "{}\n"},
		{"struct field", func() (string, error) {
			return yamlUtils.FromObjectToString(document{Name: "Asha", Meta: mapOf(map[string]any{"a": 1})})
		}, "name: Asha\nmeta:\n  a: 1\n"},
		{"nested map", func() (string, error) {
			return yamlUtils.FromObjectToString(mapOf(map[string]any{"inner": mapOf(map[string]any{"a": "true"})}))
		}, "inner:\n  a: \"true\"\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := tt.got()
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

func TestUnmarshal(t *testing.T) {
	formats := []struct {
		name         string
		toMap        func(string) (StringObjectMap, error)
		toDocument   func(string) (document, error)
		filled       string
		filledDoc    string
		missingField string
		nullField    string
		notMaps      []string
	}{
		{
			name:         "json",
			toMap:        jsonUtils.FromStringToObject[StringObjectMap],
			toDocument:   jsonUtils.FromStringToObject[document],
			filled:       `{"s":"x","f":1.5,"b":true,"n":null,"l":["a"],"m":{"k":"v"}}`,
			filledDoc:    `{"name":"Asha","meta":{"k":"v"}}`,
			missingField: `{"name":"Asha"}`,
			nullField:    `{"name":"Asha","meta":null}`,
			notMaps:      []string{`[1,2]`, `"text"`, `5`, `true`, `{"a":`, ``},
		},
		{
			name:         "yaml",
			toMap:        yamlUtils.FromStringToObject[StringObjectMap],
			toDocument:   yamlUtils.FromStringToObject[document],
			filled:       "s: x\nf: 1.5\nb: true\nn: null\nl: [a]\nm:\n  k: v\n",
			filledDoc:    "name: Asha\nmeta:\n  k: v\n",
			missingField: "name: Asha\n",
			nullField:    "name: Asha\nmeta:\n",
			notMaps:      []string{"- 1\n- 2\n", "text\n", "5\n", "true\n", "a: [1"},
		},
	}

	for _, f := range formats {
		t.Run(f.name, func(t *testing.T) {
			t.Run("filled", func(t *testing.T) {
				got, err := f.toMap(f.filled)
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				assertMap(t, got, map[string]any{
					"s": "x", "f": 1.5, "b": true, "n": nil,
					"l": []any{"a"}, "m": map[string]any{"k": "v"},
				})
			})

			t.Run("null is an empty writable map", func(t *testing.T) {
				got, err := f.toMap("null")
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				got.Set("a", 1)
				assertMap(t, got, map[string]any{"a": 1})
			})

			t.Run("struct field", func(t *testing.T) {
				got, err := f.toDocument(f.filledDoc)
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				if got.Name != "Asha" {
					t.Errorf("got name %q, want Asha", got.Name)
				}
				assertMap(t, got.Meta, map[string]any{"k": "v"})
			})

			for name, input := range map[string]string{"missing": f.missingField, "null": f.nullField} {
				t.Run(name+" struct field is writable", func(t *testing.T) {
					got, err := f.toDocument(input)
					if err != nil {
						t.Fatalf("unexpected error: %v", err)
					}
					got.Meta.Set("a", 1)
					assertMap(t, got.Meta, map[string]any{"a": 1})
				})
			}

			for _, input := range f.notMaps {
				t.Run("rejects "+input, func(t *testing.T) {
					if got, err := f.toMap(input); err == nil {
						t.Errorf("expected an error, got %v", got.ToMap())
					}
				})
			}
		})
	}
}
