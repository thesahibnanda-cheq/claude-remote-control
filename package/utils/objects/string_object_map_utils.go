package objectsUtils

import (
	"reflect"
	"time"

	jsonUtils "github.com/thesahibnanda-cheq/claude-remote-control/package/utils/json"
)

type StringObjectMap struct {
	m map[string]any
}

func NewStringObjectMap() StringObjectMap {
	return StringObjectMap{
		m: make(map[string]any),
	}
}

func NewStringObjectMapWithValues(values map[string]any) StringObjectMap {
	s := NewStringObjectMap()
	for k, v := range values {
		s.m[k] = v
	}
	return s
}

func (s StringObjectMap) Get(key string) (any, bool) {
	value, exists := s.m[key]
	return value, exists
}

func (s *StringObjectMap) Set(key string, value any) {
	if s.m == nil {
		s.m = make(map[string]any)
	}
	s.m[key] = value
}

func (s StringObjectMap) Delete(key string) {
	delete(s.m, key)
}

func (s StringObjectMap) Has(key string) bool {
	_, exists := s.m[key]
	return exists
}

func (s StringObjectMap) Keys() []string {
	keys := make([]string, 0, len(s.m))
	for k := range s.m {
		keys = append(keys, k)
	}
	return keys
}

func (s StringObjectMap) Values() []any {
	values := make([]any, 0, len(s.m))
	for _, v := range s.m {
		values = append(values, v)
	}
	return values
}

func (s StringObjectMap) Len() int {
	return len(s.m)
}

func (s StringObjectMap) Clear() {
	for k := range s.m {
		delete(s.m, k)
	}
}

func (s StringObjectMap) Clone() StringObjectMap {
	return NewStringObjectMapWithValues(s.m)
}

func (s StringObjectMap) ToMap() map[string]any {
	return s.Clone().m
}

func (s StringObjectMap) Union(other StringObjectMap) StringObjectMap {
	union := s.Clone()
	for k, v := range other.m {
		union.m[k] = v
	}
	return union
}

func (s StringObjectMap) Intersection(other StringObjectMap) StringObjectMap {
	intersection := NewStringObjectMap()
	for k, v := range s.m {
		if other.Has(k) {
			intersection.m[k] = v
		}
	}
	return intersection
}

func (s StringObjectMap) Difference(other StringObjectMap) StringObjectMap {
	difference := NewStringObjectMap()
	for k, v := range s.m {
		if !other.Has(k) {
			difference.m[k] = v
		}
	}
	return difference
}

func (s StringObjectMap) SymmetricDifference(other StringObjectMap) StringObjectMap {
	symmetricDifference := NewStringObjectMap()
	for k, v := range s.m {
		if !other.Has(k) {
			symmetricDifference.m[k] = v
		}
	}
	for k, v := range other.m {
		if !s.Has(k) {
			symmetricDifference.m[k] = v
		}
	}
	return symmetricDifference
}

func (s StringObjectMap) IsEmpty() bool {
	return s.Len() == 0
}

func (s StringObjectMap) Equal(other StringObjectMap) bool {
	return s.Len() == other.Len() && s.IsSubset(other)
}

func (s StringObjectMap) IsSubset(other StringObjectMap) bool {
	for k, v := range s.m {
		if ov, exists := other.Get(k); !exists || !reflect.DeepEqual(v, ov) {
			return false
		}
	}
	return true
}

func (s StringObjectMap) IsSuperset(other StringObjectMap) bool {
	return other.IsSubset(s)
}

func (s StringObjectMap) IsDisjoint(other StringObjectMap) bool {
	return s.Intersection(other).IsEmpty()
}

func (s StringObjectMap) Pick(keys ...string) StringObjectMap {
	picked := NewStringObjectMap()
	for _, k := range keys {
		if v, exists := s.Get(k); exists {
			picked.m[k] = v
		}
	}
	return picked
}

func GetAsFromStringObjectMap[T any](s StringObjectMap, key string) (T, bool) {
	value, ok := s.m[key].(T)
	return value, ok
}

func (s StringObjectMap) String(key string) (string, bool) {
	return GetAsFromStringObjectMap[string](s, key)
}

func (s StringObjectMap) Bool(key string) (bool, bool) {
	return GetAsFromStringObjectMap[bool](s, key)
}

func (s StringObjectMap) Int(key string) (int, bool) {
	return GetAsFromStringObjectMap[int](s, key)
}

func (s StringObjectMap) Int8(key string) (int8, bool) {
	return GetAsFromStringObjectMap[int8](s, key)
}

func (s StringObjectMap) Int16(key string) (int16, bool) {
	return GetAsFromStringObjectMap[int16](s, key)
}

func (s StringObjectMap) Int32(key string) (int32, bool) {
	return GetAsFromStringObjectMap[int32](s, key)
}

func (s StringObjectMap) Int64(key string) (int64, bool) {
	return GetAsFromStringObjectMap[int64](s, key)
}

func (s StringObjectMap) Uint(key string) (uint, bool) {
	return GetAsFromStringObjectMap[uint](s, key)
}

func (s StringObjectMap) Uint8(key string) (uint8, bool) {
	return GetAsFromStringObjectMap[uint8](s, key)
}

func (s StringObjectMap) Uint16(key string) (uint16, bool) {
	return GetAsFromStringObjectMap[uint16](s, key)
}

func (s StringObjectMap) Uint32(key string) (uint32, bool) {
	return GetAsFromStringObjectMap[uint32](s, key)
}

func (s StringObjectMap) Uint64(key string) (uint64, bool) {
	return GetAsFromStringObjectMap[uint64](s, key)
}

func (s StringObjectMap) Float32(key string) (float32, bool) {
	return GetAsFromStringObjectMap[float32](s, key)
}

func (s StringObjectMap) Float64(key string) (float64, bool) {
	return GetAsFromStringObjectMap[float64](s, key)
}

func (s StringObjectMap) Complex64(key string) (complex64, bool) {
	return GetAsFromStringObjectMap[complex64](s, key)
}

func (s StringObjectMap) Complex128(key string) (complex128, bool) {
	return GetAsFromStringObjectMap[complex128](s, key)
}

func (s StringObjectMap) Bytes(key string) ([]byte, bool) {
	return GetAsFromStringObjectMap[[]byte](s, key)
}

func (s StringObjectMap) StringSlice(key string) ([]string, bool) {
	return GetAsFromStringObjectMap[[]string](s, key)
}

func (s StringObjectMap) Slice(key string) ([]any, bool) {
	return GetAsFromStringObjectMap[[]any](s, key)
}

func (s StringObjectMap) Map(key string) (map[string]any, bool) {
	return GetAsFromStringObjectMap[map[string]any](s, key)
}

func (s StringObjectMap) Time(key string) (time.Time, bool) {
	return GetAsFromStringObjectMap[time.Time](s, key)
}

func (s StringObjectMap) Duration(key string) (time.Duration, bool) {
	return GetAsFromStringObjectMap[time.Duration](s, key)
}

func (s StringObjectMap) MarshalJSON() ([]byte, error) {
	str, err := jsonUtils.FromObjectToString(s.ToMap())
	return []byte(str), err
}

func (s *StringObjectMap) UnmarshalJSON(data []byte) error {
	values, err := jsonUtils.FromStringToObject[map[string]any](string(data))
	if err != nil {
		return err
	}
	*s = NewStringObjectMapWithValues(values)
	return nil
}

func (s StringObjectMap) MarshalYAML() (any, error) {
	return s.ToMap(), nil
}

func (s *StringObjectMap) UnmarshalYAML(unmarshal func(any) error) error {
	var raw any
	if err := unmarshal(&raw); err != nil {
		return err
	}
	var values map[string]any
	if raw != nil {
		if err := unmarshal(&values); err != nil {
			return err
		}
	}
	*s = NewStringObjectMapWithValues(values)
	return nil
}
