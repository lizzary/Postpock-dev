package httpapi

import (
	"postpock/internal/gpu"
	"postpock/internal/models"
)

type gpuSelection struct {
	Enabled *bool    `json:"enabled"`
	Devices []string `json:"devices"`
}

func (a *API) gpuRoutes() {
	noBody(a, "GET /api/gpu", func(o operation) (any, error) { return a.Models.GPU.Snapshot(), nil })
	for pattern, kind := range map[string]string{
		"POST /api/gpu/check":     "gpu-check",
		"POST /api/gpu/runtime":   "gpu-install",
		"DELETE /api/gpu/runtime": "gpu-remove",
	} {
		noBody(a, pattern, func(o operation) (any, error) {
			id, err := a.Models.GPU.Start(kind)
			return models.Accepted{TaskID: id}, err
		})
	}
	route(a, "PUT /api/gpu/use", func(o operation, in gpuSelection) (any, error) {
		if in.Enabled == nil {
			return nil, invalid("enabled")
		}
		if err := a.Models.GPU.Use(o, gpu.Preference{Enabled: *in.Enabled, Devices: in.Devices}); err != nil {
			return nil, err
		}
		return a.Models.GPU.Snapshot(), nil
	})
}
