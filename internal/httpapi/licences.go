package httpapi

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/SilmarilSoftware/mithrandir"
)

type licenceInput struct {
	File string `path:"file" enum:"LICENSE,NOTICE,THIRD_PARTY_NOTICES" doc:"Mithrandir's licence, its notice, or the third-party notices"`
}

type licenceOutput struct {
	ContentType  string `header:"Content-Type"`
	CacheControl string `header:"Cache-Control"`
	Body         []byte
}

// registerLicences serves the licence texts that ship with Mithrandir, for
// Settings › About. They are public, like the repository they come from.
func registerLicences(api huma.API) {
	huma.Register(api, huma.Operation{
		OperationID: "getLicence",
		Method:      http.MethodGet,
		Path:        "/api/v1/licences/{file}",
		Summary:     "Mithrandir's licence, notice or third-party notices, as plain text",
		Tags:        []string{"meta"},
		Responses: map[string]*huma.Response{"200": {
			Description: "The file's text",
			Content:     map[string]*huma.MediaType{"text/plain": {}},
		}},
	}, getLicence)
}

func getLicence(_ context.Context, in *licenceInput) (*licenceOutput, error) {
	out := &licenceOutput{ContentType: "text/plain; charset=utf-8", CacheControl: "no-cache"}
	switch in.File {
	case "LICENSE":
		out.Body = mithrandir.License
	case "NOTICE":
		out.Body = mithrandir.Notice
	default:
		out.Body = mithrandir.ThirdPartyNotices
	}
	return out, nil
}
