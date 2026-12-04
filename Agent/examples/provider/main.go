package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"log"

	"openice/sdk"
)

//go:embed manifest.json
var manifest []byte

type echo struct {
	Text string `json:"text"`
}

func setup(_ context.Context, app *sdk.App) error {
	return app.RegisterFunc("echo", func(ctx context.Context, input json.RawMessage) (any, error) {
		var q echo
		if err := json.Unmarshal(input, &q); err != nil {
			return nil, err
		}
		if q.Text == "" {
			return nil, errors.New("text is required")
		}
		return q, nil
	})
}
func main() {
	if err := sdk.Serve(manifest, setup); err != nil {
		log.Fatal(err)
	}
}
