package main

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"log"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"openice/examples/presentation/lookupv1"
	"openice/sdk"
)

//go:embed manifest.json
var manifest []byte

func setup(ctx context.Context, app *sdk.App) error {
	logo := image.NewRGBA(image.Rect(0, 0, 48, 48))
	for y := 0; y < 48; y++ {
		for x := 0; x < 48; x++ {
			c := color.RGBA{R: 37, G: 37, B: 37, A: 255}
			if (x >= 13 && x < 34 && ((y >= 14 && y < 18) || (y >= 22 && y < 26) || (y >= 30 && y < 34))) || (x >= 13 && x < 17 && y >= 14 && y < 34) {
				c = color.RGBA{R: 245, G: 245, B: 245, A: 255}
			}
			logo.Set(x, y, c)
		}
	}
	var pngData bytes.Buffer
	if err := png.Encode(&pngData, logo); err != nil {
		return err
	}
	if err := app.SetLogo(ctx, pngData.Bytes()); err != nil {
		return err
	}
	lab, err := openLab(ctx, app.DB())
	if err != nil {
		return err
	}
	lookup := lookupv1.File_vm_lookup_proto.Services().ByName("VMDirectory").Methods().ByName("Lookup")
	if err := sdk.RegisterProtoFunc(app, "lookup_vm", lookup, lab.lookup); err != nil {
		return err
	}
	if err := sdk.HandleProtoWithOptions(app, http.MethodPost, "/vms/lookup", lookup, sdk.ProtoRouteOptions{
		InputLocation: "body",
	}, lab.lookup); err != nil {
		return err
	}
	if err := sdk.HandleProtoQuery(app, http.MethodGet, "/vms/lookup", lookup, lab.lookup); err != nil {
		return err
	}
	if err := app.RegisterFunc("list_vms", func(ctx context.Context, _ json.RawMessage) (any, error) {
		return lab.list(ctx)
	}); err != nil {
		return err
	}
	if err := app.RegisterFunc("power_vm", lab.powerCall); err != nil {
		return err
	}
	if err := app.Handle("GET", "/vms", func(c *gin.Context) {
		vms, err := lab.list(c.Request.Context())
		if err != nil {
			c.JSON(500, gin.H{"error": err.Error()})
			return
		}
		c.JSON(200, vms)
	}); err != nil {
		return err
	}
	if err := app.Handle("POST", "/vms/:id/power", func(c *gin.Context) {
		var input struct {
			Action string `json:"action" binding:"required,oneof=start shutdown restart pause resume power_off"`
		}
		if err := c.ShouldBindJSON(&input); err != nil {
			c.JSON(400, gin.H{"error": err.Error()})
			return
		}
		if err := lab.power(c.Request.Context(), c.Param("id"), input.Action); err != nil {
			c.JSON(409, gin.H{"error": err.Error()})
			return
		}
		c.JSON(200, gin.H{"ok": true})
	}); err != nil {
		return err
	}
	if err := app.Handle("GET", "/status", func(c *gin.Context) {
		var cfg struct {
			Limit int `json:"limit"`
		}
		if e := app.Config(c.Request.Context(), &cfg); e != nil {
			c.JSON(500, gin.H{"error": e.Error()})
			return
		}
		c.JSON(200, cfg)
	}); err != nil {
		return err
	}
	return app.RegisterFunc("echo", func(_ context.Context, msg json.RawMessage) (any, error) {
		var input struct {
			Text string `json:"text"`
		}
		if err := json.Unmarshal(msg, &input); err != nil {
			return nil, err
		}
		input.Text = strings.TrimSpace(input.Text)
		return input, nil
	})
}
func main() {
	if err := sdk.Serve(manifest, setup); err != nil {
		log.Fatal(err)
	}
}
