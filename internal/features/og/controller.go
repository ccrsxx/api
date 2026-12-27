package og

import (
	"io"
	"log/slog"
	"net/http"

	"github.com/ccrsxx/api/internal/api"
)

type Controller struct {
	service       *Service
	isDevelopment bool
}

type ControllerConfig struct {
	IsDevelopment bool
}

func NewController(svc *Service, cfg ControllerConfig) *Controller {
	return &Controller{
		service:       svc,
		isDevelopment: cfg.IsDevelopment,
	}
}

func (c *Controller) GetOg(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()

	imageStream, err := c.service.GetOg(r.Context(), q.Encode())

	if err != nil {
		api.HandleHTTPError(w, r, err)
		return
	}

	defer func() {
		if err := imageStream.Close(); err != nil {
			slog.ErrorContext(r.Context(), "failed to close image stream", "error", err)
		}
	}()

	w.Header().Set("Content-Type", "image/png")

	if !c.isDevelopment {
		w.Header().Set("Cache-Control", api.CacheControlImmutable)
	}

	if _, err := io.Copy(w, imageStream); err != nil {
		slog.WarnContext(r.Context(), "og response write error", "error", err)
	}
}
