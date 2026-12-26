package domwisp

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
)

// LoadConfig reads browser preferences from a JSON file. Set Config.Origin
// and any profile credentials separately before calling [New].
func LoadConfig(path string) (Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Config{}, err
	}
	var file *struct {
		JavaScript JavaScriptConfig `json:"javascript"`
		Browser    BrowserConfig    `json:"browser"`
		Screen     Screen           `json:"screen"`
		Viewport   Viewport         `json:"viewport"`
		Navigation struct {
			AllowExternal bool `json:"allowExternal"`
			AllowPost     bool `json:"allowPost"`
		} `json:"navigation"`
		Snapshot SnapshotConfig `json:"snapshot"`
		Uploads  UploadConfig   `json:"uploads"`
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&file); err != nil {
		return Config{}, fmt.Errorf("%s: %w", path, err)
	}
	if file == nil || dec.Decode(new(any)) != io.EOF {
		return Config{}, fmt.Errorf("%s: expected a single JSON object", path)
	}
	return Config{
		Browser: file.Browser, Screen: file.Screen, Viewport: file.Viewport,
		JavaScript: file.JavaScript, Snapshot: file.Snapshot, Uploads: file.Uploads,
		AllowExternal: file.Navigation.AllowExternal, AllowPost: file.Navigation.AllowPost,
	}, nil
}
