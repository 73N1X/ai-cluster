package main

import "net/http"

type openAIModel struct {
	ID      string `json:"id"`
	Object  string `json:"object"`
	Created int64  `json:"created"`
	OwnedBy string `json:"owned_by"`
}

func listOpenAIModels(
	w http.ResponseWriter,
	r *http.Request,
) {
	if masterModelCatalog == nil {
		openAIError(
			w, 503,
			"Model catalog unavailable",
			"server_error",
			"catalog_unavailable",
		)
		return
	}

	models := make(
		[]openAIModel,
		0,
		len(masterModelCatalog.Models),
	)

	for _, model := range masterModelCatalog.Models {
		models = append(models, openAIModel{
			ID:      model.ID,
			Object:  "model",
			Created: 0,
			OwnedBy: "ai-cluster",
		})
	}

	respond(w, 200, map[string]any{
		"object": "list",
		"data":   models,
	})
}
