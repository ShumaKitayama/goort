package fixture

import "github.com/goort-dev/goort/internal/privacy"

type EmptyInput struct{}

type HealthOutput struct {
	Status string `json:"status"`
}

type MeOutput struct {
	Subject string `json:"subject"`
}

type CreateOrderInput struct {
	Path struct {
		TenantID string `path:"tenantId" goort:"required,uuid"`
	}
	Query struct {
		DryRun bool `query:"dryRun"`
	}
	Headers struct {
		IdempotencyKey string `header:"Idempotency-Key" goort:"required,uuid"`
	}
	Body struct {
		ProductID    string                    `json:"productId" goort:"required,uuid"`
		Quantity     int32                     `json:"quantity" goort:"required,min=1,max=100"`
		AmountMicros int64                     `json:"amountMicros,string" goort:"required,min=1"`
		Note         *string                   `json:"note,omitzero"`
		ContactEmail privacy.Sensitive[string] `json:"contactEmail" goort:"required,email"`
	}
}

type CreateOrderOutput struct {
	OrderID      string  `json:"orderId"`
	AmountMicros int64   `json:"amountMicros,string"`
	Note         *string `json:"note,omitzero"`
	Status       string  `json:"status"`
}
