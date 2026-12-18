package jsonUtils

import (
	"reflect"
	"strings"
	"testing"
)

type address struct {
	City string `json:"city"`
}

type person struct {
	Name    string   `json:"name"`
	Age     int      `json:"age"`
	Email   string   `json:"email,omitempty"`
	Tags    []string `json:"tags"`
	Address *address `json:"address"`
}

func TestFromStringToObject_Struct(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  person
	}{
		{
			name:  "all fields",
			input: `{"name":"Asha","age":30,"email":"a@example.com","tags":["x","y"],"address":{"city":"Pune"}}`,
			want:  person{Name: "Asha", Age: 30, Email: "a@example.com", Tags: []string{"x", "y"}, Address: &address{City: "Pune"}},
		},
		{
			name:  "missing fields stay zero",
			input: `{"name":"Asha"}`,
			want:  person{Name: "Asha"},
		},
		{
			name:  "unknown fields are ignored",
			input: `{"name":"Asha","unknown":true}`,
			want:  person{Name: "Asha"},
		},
		{
			name:  "unicode and escapes",
			input: `{"name":"आशा \"A\"\n"}`,
			want:  person{Name: "आशा \"A\"\n"},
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
	t.Run("pointer", func(t *testing.T) {
		got, err := FromStringToObject[*person](`{"name":"Asha"}`)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got == nil || got.Name != "Asha" {
			t.Errorf("got %+v, want pointer to person named Asha", got)
		}
	})

	t.Run("slice", func(t *testing.T) {
		got, err := FromStringToObject[[]int](`[1,2,3]`)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if want := []int{1, 2, 3}; !reflect.DeepEqual(got, want) {
			t.Errorf("got %v, want %v", got, want)
		}
	})

	t.Run("map", func(t *testing.T) {
		got, err := FromStringToObject[map[string]int](`{"a":1,"b":2}`)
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
		{"empty string", ``},
		{"truncated object", `{"name":"Asha"`},
		{"wrong field type", `{"age":"thirty"}`},
		{"trailing data", `{"name":"Asha"} extra`},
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
		if want := `{"name":"Asha","age":30,"tags":["x"],"address":{"city":"Pune"}}`; got != want {
			t.Errorf("got %s, want %s", got, want)
		}
	})

	t.Run("nil pointer", func(t *testing.T) {
		got, err := FromObjectToString[*person](nil)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got != "null" {
			t.Errorf("got %s, want null", got)
		}
	})

	t.Run("html is not escaped", func(t *testing.T) {
		got, err := FromObjectToString("<a> & b")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if want := `"<a> & b"`; got != want {
			t.Errorf("got %s, want %s", got, want)
		}
	})

	t.Run("unsupported type", func(t *testing.T) {
		if got, err := FromObjectToString(make(chan int)); err == nil {
			t.Errorf("expected an error, got result %q", got)
		}
	})
}

func TestFromObjectToIndentedString(t *testing.T) {
	t.Run("map keys are sorted and indented", func(t *testing.T) {
		got, err := FromObjectToIndentedString(map[string]any{"b": 1, "a": []string{"<x>"}, "c": map[string]any{}})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		want := "{\n  \"a\": [\n    \"<x>\"\n  ],\n  \"b\": 1,\n  \"c\": {}\n}"
		if got != want {
			t.Errorf("got\n%s\nwant\n%s", got, want)
		}
	})

	t.Run("unsupported type", func(t *testing.T) {
		if got, err := FromObjectToIndentedString(make(chan int)); err == nil {
			t.Errorf("expected an error, got result %q", got)
		}
	})
}

func TestFromStringToObjectKeepingNumbers(t *testing.T) {
	input := `{"big":12345678901234567890,"small":10,"fraction":1.50,"nested":[2e3]}`
	got, err := FromStringToObjectKeepingNumbers[map[string]any](input)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	back, err := FromObjectToString(got)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	for _, number := range []string{"12345678901234567890", ":10", "1.50", "2e3"} {
		if !strings.Contains(back, number) {
			t.Errorf("number %s was not kept exactly: %s", number, back)
		}
	}

	if got, err := FromStringToObjectKeepingNumbers[map[string]any](`{"a":`); err == nil {
		t.Errorf("expected an error, got result %+v", got)
	}
}
