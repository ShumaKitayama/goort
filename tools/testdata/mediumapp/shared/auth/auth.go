package auth

import (
	"context"
	"net/http"

	"github.com/ShumaKitayama/goort"
)

type Provider struct{}

func (Provider) Authenticate(*http.Request) (goort.Identity, error) {
	return goort.Identity{Principal: "med-user"}, nil
}
func (Provider) AuthorizeAuth(context.Context, goort.Identity, string) error           { return nil }
func (Provider) AuthorizeTenant(context.Context, goort.Identity, string, string) error { return nil }
