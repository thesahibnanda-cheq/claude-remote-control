package yamlUtils

import (
	"reflect"
	"testing"
)

type address struct {
	City string `yaml:"city"`
}

type person struct {
	Name    string   `yaml:"name"`
	Age     int      `yaml:"age"`
	Email   string   `yaml:"email,omitempty"`
	Tags    []string `yaml:"tags"`
	Address *address `yaml:"address"`
}

func TestFromStringToObject_Struct(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  person
	}{
		{
			name:  "all fields",
			input: "name: Asha\nage: 30\nemail: a@example.com\ntags:\n  - x\n  - \"y\"\naddress:\n  city: Pune\n",
			want:  person{Name: "Asha", Age: 30, Email: "a@example.com", Tags: []string{"x", "y"}, Address: &address{City: "Pune"}},
		},
		{
			name:  "missing fields stay zero",
			input: "name: Asha\n",
			want:  person{Name: "Asha"},
		},
		{
			name:  "unknown fields are ignored",
			input: "name: Asha\nunknown: true\n",
			want:  person{Name: "Asha"},
		},
		{
			name:  "comments and flow style",
			input: "# a person\nname: आशा # inline\ntags: [x, z]\n",
			want:  person{Name: "आशा", Tags: []string{"x", "z"}},
		},
		{
			name:  "empty document gives zero value",
			input: "",
			want:  person{},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := FromStringToObject[person](tt.input)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("got %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestFromStringToObject_OtherTypes(t *testing.T) {
	t.Run("any", func(t *testing.T) {
		got, err := FromStringToObject[any]("name: Asha\n")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if want := map[string]any{"name": "Asha"}; !reflect.DeepEqual(got, want) {
			t.Errorf("got %#v, want %#v", got, want)
		}
	})

	t.Run("slice", func(t *testing.T) {
		got, err := FromStringToObject[[]int]("- 1\n- 2\n- 3\n")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if want := []int{1, 2, 3}; !reflect.DeepEqual(got, want) {
			t.Errorf("got %v, want %v", got, want)
		}
	})

	t.Run("map", func(t *testing.T) {
		got, err := FromStringToObject[map[string]int]("a: 1\nb: 2\n")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if want := map[string]int{"a": 1, "b": 2}; !reflect.DeepEqual(got, want) {
			t.Errorf("got %v, want %v", got, want)
		}
	})
}

func TestFromStringToObject_InvalidInput(t *testing.T) {
	tests := []struct {
		name  string
		input string
	}{
		{"unclosed flow sequence", "tags: [x, z"},
		{"wrong field type", "age: thirty\n"},
		{"scalar instead of mapping", "just text\n"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got, err := FromStringToObject[person](tt.input); err == nil {
				t.Errorf("expected an error, got result %+v", got)
			}
		})
	}
}

func TestFromObjectToString(t *testing.T) {
	t.Run("struct", func(t *testing.T) {
		got, err := FromObjectToString(person{Name: "Asha", Age: 30, Tags: []string{"x"}, Address: &address{City: "Pune"}})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if want := "name: Asha\nage: 30\ntags:\n- x\naddress:\n  city: Pune\n"; got != want {
			t.Errorf("got:\n%s\nwant:\n%s", got, want)
		}
	})

	t.Run("nil pointer", func(t *testing.T) {
		got, err := FromObjectToString[*person](nil)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if want := "null\n"; got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	})

	t.Run("ambiguous strings are quoted", func(t *testing.T) {
		got, err := FromObjectToString([]string{"true", "123"})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if want := "- \"true\"\n- \"123\"\n"; got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	})

	t.Run("unsupported type", func(t *testing.T) {
		if got, err := FromObjectToString(make(chan int)); err == nil {
			t.Errorf("expected an error, got result %q", got)
		}
	})
}
