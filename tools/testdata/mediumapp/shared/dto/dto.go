package dto

import "github.com/ShumaKitayama/goort"

type TenantUUID = string

type Address struct {
	City    string `json:"city" goort:"required,minLen=1"`
	Country string `json:"country" goort:"required,minLen=2,maxLen=2"`
}

type StatusOut struct {
	Status string `json:"status"`
}

type TenantPath struct {
	Path struct {
		TenantID TenantUUID `path:"tenantId" goort:"required,uuid"`
	}
}

type ContactIn struct {
	Path struct {
		TenantID TenantUUID `path:"tenantId" goort:"required,uuid"`
	}
	Body struct {
		Email   goort.Sensitive[string] `json:"email" goort:"required,email"`
		Address Address                 `json:"address" goort:"required"`
	}
}
