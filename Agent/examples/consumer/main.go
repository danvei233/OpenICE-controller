package main

import (
	"context"
	_ "embed"
	"log"
	"time"

	"github.com/gin-gonic/gin"
	"openice/sdk"
)

//go:embed manifest.json
var manifest []byte

type echo struct {
	Text string `json:"text" binding:"required"`
}
type EchoRecord struct {
	ID        uint `gorm:"primaryKey"`
	Text      string
	CreatedAt time.Time
}

func setup(ctx context.Context, app *sdk.App) error {
	if err := app.DB().WithContext(ctx).AutoMigrate(&EchoRecord{}); err != nil {
		return err
	}
	return app.Handle("POST", "/echo", func(c *gin.Context) {
		var req, reply echo
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(400, gin.H{"error": "a nonempty text field is required"})
			return
		}
		ctx := c.Request.Context()
		if err := app.Call(ctx, "com.example.provider", "echo", req, &reply); err != nil {
			c.JSON(502, gin.H{"error": err.Error()})
			return
		}
		if err := app.DB().WithContext(ctx).Create(&EchoRecord{Text: reply.Text}).Error; err != nil {
			c.JSON(500, gin.H{"error": "could not persist echo"})
			return
		}
		c.JSON(200, reply)
	})
}
func main() {
	if err := sdk.Serve(manifest, setup); err != nil {
		log.Fatal(err)
	}
}
