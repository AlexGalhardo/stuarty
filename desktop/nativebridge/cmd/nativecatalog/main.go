// Command nativecatalog flattens the shared web translations for the native UI.
package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
)

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: nativecatalog <en|pt-BR>")
		os.Exit(2)
	}
	if err := run(os.Args[1]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(language string) error {
	var path string
	switch language {
	case "en":
		path = "web/resources/lang/en.json"
	case "pt-BR":
		path = "web/resources/lang/pt-BR.json"
	default:
		return fmt.Errorf("unsupported native translation catalogue %q", language)
	}

	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var catalogue map[string]any
	if err := json.Unmarshal(raw, &catalogue); err != nil {
		return err
	}
	stringsByKey := make(map[string]string)
	flatten("", catalogue, stringsByKey)
	keys := make([]string, 0, len(stringsByKey))
	for key := range stringsByKey {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	out := bufio.NewWriter(os.Stdout)
	for _, key := range keys {
		value := stringsByKey[key]
		if strings.ContainsRune(key, 0) || strings.ContainsRune(value, 0) {
			return fmt.Errorf("NUL byte in translation %q", key)
		}
		if _, err := fmt.Fprintf(out, "%s\x00%s\x00", key, value); err != nil {
			return err
		}
	}
	return out.Flush()
}

func flatten(prefix string, node map[string]any, out map[string]string) {
	for name, value := range node {
		key := prefix + name
		switch value := value.(type) {
		case string:
			out[key] = value
		case map[string]any:
			flatten(key+".", value, out)
		}
	}
}
