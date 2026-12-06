package billing

import (
	"net/http"

	"github.com/ShumaKitayama/goort"
	"github.com/ShumaKitayama/goort/tools/testdata/mediumapp/shared/dto"
)

func Invoices(goort.TenantContext, dto.TenantPath) (dto.StatusOut, error) {
	return dto.StatusOut{Status: "invoices"}, nil
}

func Charge(goort.TenantContext, dto.ContactIn) (dto.StatusOut, error) {
	return dto.StatusOut{Status: "charged"}, nil
}

func InvoicesRoute() goort.Route {
	return goort.TenantGet(goort.TenantSpec{ID: "billing.invoices", Path: "/api/tenants/{tenantId}/billing/invoices", Permission: "billing:read"}, Invoices)
}

func ChargeRoute() goort.Route {
	return goort.TenantPost(goort.TenantSpec{ID: "billing.charge", Path: "/api/tenants/{tenantId}/billing/charge", Permission: "billing:write", Status: http.StatusCreated}, Charge)
}
