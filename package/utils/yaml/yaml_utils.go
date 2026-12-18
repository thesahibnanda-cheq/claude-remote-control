package yamlUtils

import (
	"github.com/goccy/go-yaml"
)

func FromStringToObject[T any](str string) (T, error) {
	result := new(T)
	err := yaml.Unmarshal([]byte(str), result)
	return *result, err
}

func FromObjectToString[T any](obj T) (string, error) {
	bytes, err := yaml.Marshal(obj)
	return string(bytes), err
}
