package queue

import (
	"errors"
	"strings"
	"unicode/utf8"
)

const serviceNameMaxLength = 80

var (
	ErrManagerForbidden   = errors.New("branch manager access required")
	ErrInvalidServiceName = errors.New("invalid service name")
	ErrDuplicateService   = errors.New("duplicate service name")
	ErrServiceNotFound    = errors.New("service not found")
)

// ManagedBranch is a branch explicitly assigned to a branch manager.
type ManagedBranch struct {
	ID       string `json:"id" binding:"required"`
	Name     string `json:"name" binding:"required"`
	Timezone string `json:"timezone,omitempty"`
}

// ManagedService is a branch service as seen by its manager, including disabled services.
type ManagedService struct {
	ID     string `json:"id" binding:"required"`
	Name   string `json:"name" binding:"required"`
	Active bool   `json:"active" binding:"required"`
}

func normalizeServiceName(name string) (string, bool) {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > serviceNameMaxLength {
		return "", false
	}
	return name, true
}
