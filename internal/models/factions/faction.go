package factions

import (
	"time"

	"github.com/google/uuid"
)

type Faction struct {
	ID               uuid.UUID `json:"id" db:"id"`
	Name             string    `json:"name" db:"name"`
	Tag              string    `json:"tag" db:"tag"`
	Type             string    `json:"type" db:"type"`
	Description      string    `json:"description" db:"description"`
	Color            string    `json:"color" db:"color"`
	DiscordRoleID    string    `json:"discord_role_id" db:"discord_role_id"`
	DiscordChannelID string    `json:"discord_channel_id" db:"discord_channel_id"`
	IsHidden         bool      `json:"is_hidden" db:"is_hidden"`
	MaxMembers       int       `json:"max_members" db:"max_members"`
	MemberCount      int       `json:"member_count" db:"-"`
	CreatedAt        time.Time `json:"created_at" db:"created_at"`
	UpdatedAt        time.Time `json:"updated_at" db:"updated_at"`
}

type FactionMember struct {
	ID          uuid.UUID       `json:"id" db:"id"`
	FactionID   uuid.UUID       `json:"faction_id" db:"faction_id"`
	UserID      uuid.UUID       `json:"user_id" db:"user_id"`
	RankTitle   string          `json:"rank_title" db:"rank_title"`
	RankLevel   int             `json:"rank_level" db:"rank_level"`
	IsLeader    bool            `json:"is_leader" db:"is_leader"`
	IsSubleader bool            `json:"is_subleader" db:"is_subleader"`
	Permissions map[string]bool `json:"permissions" db:"permissions"`
	JoinDate    time.Time       `json:"join_date" db:"join_date"`
	LeaveDate   *time.Time      `json:"leave_date,omitempty" db:"leave_date"`

	// Joined fields
	Username  string `json:"username,omitempty" db:"-"`
	AvatarURL string `json:"avatar_url,omitempty" db:"-"`
}
