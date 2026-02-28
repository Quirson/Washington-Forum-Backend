package models

import (
	"time"

	"github.com/google/uuid"
)

type User struct {
	ID           uuid.UUID `json:"id" db:"id"`
	Username     string    `json:"username" db:"username"`
	Email        string    `json:"email" db:"email"`
	PasswordHash string    `json:"-" db:"password_hash"`
	AvatarURL    string    `json:"avatar_url" db:"avatar_url"`

	DiscordID       string `json:"discord_id" db:"discord_id"`
	DiscordUsername string `json:"discord_username" db:"discord_username"`
	DiscordAvatar   string `json:"discord_avatar" db:"discord_avatar"`

	SAMPName    string `json:"samp_name" db:"samp_name"`
	SAMPFaction string `json:"samp_faction" db:"samp_faction"`
	SAMPRank    string `json:"samp_rank" db:"samp_rank"`

	TotalPosts     int `json:"total_posts" db:"total_posts"`
	TotalLikes     int `json:"total_likes" db:"total_likes"`
	TotalFollowers int `json:"total_followers" db:"total_followers"`
	TotalFollowing int `json:"total_following" db:"total_following"`

	JoinDate time.Time `json:"join_date" db:"join_date"`
	LastSeen time.Time `json:"last_seen" db:"last_seen"`
	IsBanned bool      `json:"is_banned" db:"is_banned"`

	CreatedAt time.Time `json:"created_at" db:"created_at"`
	UpdatedAt time.Time `json:"updated_at" db:"updated_at"`
}

type UserCreate struct {
	Username string `json:"username" validate:"required,min=3,max=50"`
	Email    string `json:"email" validate:"required,email"`
	Password string `json:"password" validate:"required,min=6"`
}

type UserLogin struct {
	Email    string `json:"email" validate:"required,email"`
	Password string `json:"password" validate:"required"`
}

type UserProfile struct {
	ID             uuid.UUID `json:"id"`
	Username       string    `json:"username"`
	AvatarURL      string    `json:"avatar_url"`
	DiscordID      string    `json:"discord_id,omitempty"`
	SAMPName       string    `json:"samp_name"`
	SAMPFaction    string    `json:"samp_faction"`
	SAMPRank       string    `json:"samp_rank"`
	TotalPosts     int       `json:"total_posts"`
	TotalLikes     int       `json:"total_likes"`
	TotalFollowers int       `json:"total_followers"`
	JoinDate       time.Time `json:"join_date"`
	LastSeen       time.Time `json:"last_seen"`
	IsOnline       bool      `json:"is_online"`
}
