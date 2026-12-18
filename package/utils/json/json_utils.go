package jsonUtils

import (
	"github.com/bytedance/sonic"
)

const _indent = "  "

var (
	_configFastest     = sonic.ConfigFastest
	_configSorted      = sonic.Config{SortMapKeys: true}.Froze()
	_configExactNumber = sonic.Config{UseNumber: true}.Froze()
)

func FromStringToObject[T any](str string) (T, error) {
	var result T
	err := _configFastest.UnmarshalFromString(str, &result)
	return result, err
}

func FromStringToObjectKeepingNumbers[T any](str string) (T, error) {
	var result T
	err := _configExactNumber.UnmarshalFromString(str, &result)
	return result, err
}

func FromObjectToString[T any](obj T) (string, error) {
	return _configFastest.MarshalToString(obj)
}

func FromObjectToIndentedString[T any](obj T) (string, error) {
	data, err := _configSorted.MarshalIndent(obj, "", _indent)
	return string(data), err
}
