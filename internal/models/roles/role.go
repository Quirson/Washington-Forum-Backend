package roles

import (
	"time"

	"github.com/google/uuid"
)

type DiscordRole struct {
	ID              uuid.UUID `json:"id" db:"id"`
	DiscordRoleID   string    `json:"discord_role_id" db:"discord_role_id"`
	Name            string    `json:"name" db:"name"`
	DisplayName     string    `json:"display_name" db:"display_name"`
	Color           string    `json:"color" db:"color"`
	Priority        int       `json:"priority" db:"priority"`
	IsStaff         bool      `json:"is_staff" db:"is_staff"`
	IsHidden        bool      `json:"is_hidden" db:"is_hidden"`
	PermissionsMask int64     `json:"permissions_mask" db:"permissions_mask"`
	CreatedAt       time.Time `json:"created_at" db:"created_at"`
}

type UserRole struct {
	UserID     uuid.UUID `json:"user_id" db:"user_id"`
	RoleID     uuid.UUID `json:"role_id" db:"role_id"`
	AssignedAt time.Time `json:"assigned_at" db:"assigned_at"`
	AssignedBy uuid.UUID `json:"assigned_by" db:"assigned_by"`
}

type Permission struct {
	ID          uuid.UUID `json:"id" db:"id"`
	Code        string    `json:"code" db:"code"`
	Name        string    `json:"name" db:"name"`
	Description string    `json:"description" db:"description"`
	Category    string    `json:"category" db:"category"`
}
