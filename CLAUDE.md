# claudeRemoteControl

## JSON and YAML

All code in this repo converts JSON and YAML only through these packages:

- JSON: `package/utils/json` (`jsonUtils`)
- YAML: `package/utils/yaml` (`yamlUtils`)

Both expose `FromStringToObject[T](str) (T, error)` and `FromObjectToString[T](obj) (string, error)`.

Do not import `encoding/json`, `sonic`, `go-yaml` or any other JSON/YAML library elsewhere. If something is missing, add it to these packages with a test.

Never pass a pointer type to `yamlUtils.FromStringToObject`. `FromStringToObject[*Config](str)` returns `nil` with no error, even for valid YAML. Use `FromStringToObject[Config](str)` and take `&cfg` if a pointer is needed. Pointer fields inside a struct are fine.

## Comments

Do not write comments in code, including tests. Use clear names instead. Only compiler directives such as `//go:build` and `//go:embed` are allowed.
