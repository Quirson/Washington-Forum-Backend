package handlers

import (
	"encoding/json"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
)

type FactionApplicationDTO struct {
	ID              uuid.UUID  `json:"id"`
	FactionID       uuid.UUID  `json:"faction_id"`
	UserID          uuid.UUID  `json:"user_id"`
	FullName        string     `json:"full_name"`
	PhoneNumber     string     `json:"phone_number"`
	Location        string     `json:"location"`
	TimezoneCountry string     `json:"timezone_country"`
	WhyJoin         string     `json:"why_join"`
	Qualification   string     `json:"qualification"`
	DrivingLicense  bool       `json:"driving_license"`
	PastMember      bool       `json:"past_member"`
	PunishedBefore  bool       `json:"punished_before"`
	KnowsRules      bool       `json:"knows_rules"`
	Status          string     `json:"status"`
	ReviewedBy      *uuid.UUID `json:"reviewed_by"`
	ReviewReason    *string    `json:"review_reason"`
	CreatedAt       time.Time  `json:"created_at"`
	UpdatedAt       *time.Time `json:"updated_at"`
}

func wordCount(s string) int {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0
	}
	return len(strings.Fields(s))
}
func countWords(s string) int {
	parts := strings.Fields(strings.TrimSpace(s))
	return len(parts)
}

// GET /factions/:id/applications (PUBLIC)
func (h *FactionHandler) GetFactionApplications(w http.ResponseWriter, r *http.Request) {
	vars := mux.Vars(r)
	factionID, err := uuid.Parse(vars["id"])
	if err != nil {
		respondError(w, "Invalid faction id", http.StatusBadRequest)
		return
	}

	type Item struct {
		ID        string  `json:"id"`
		FactionID string  `json:"faction_id"`
		UserID    string  `json:"user_id"`
		Username  string  `json:"username"`
		AvatarURL *string `json:"avatar_url"`
		Status    string  `json:"status"`

		FullName          string `json:"full_name"`
		PhoneNumber       string `json:"phone_number"`
		ResidenceLocation string `json:"residence_location"`
		JoinReason        string `json:"join_reason"`
		QualificationText string `json:"qualification_text"`
		HasDrivingLicence bool   `json:"has_driving_licence"`
		WasPastMember     bool   `json:"was_past_member"`
		TimezoneCountry   string `json:"timezone_country"`
		PunishedBefore    bool   `json:"punished_before"`
		KnowsFactionRules bool   `json:"knows_faction_rules"`

		ReviewedBy         *string    `json:"reviewed_by"`
		ReviewedByUsername *string    `json:"reviewed_by_username"` // ← IMPORTANTE
		ReviewedAt         *time.Time `json:"reviewed_at"`
		ReviewNote         *string    `json:"review_note"`

		CreatedAt time.Time `json:"created_at"`
		UpdatedAt time.Time `json:"updated_at"`
	}

	rows, err := h.DB.Query(`
		SELECT
		  a.id, a.faction_id, a.user_id,
		  u.username, u.avatar_url,
		  a.status,
		  a.full_name, a.phone_number, a.residence_location,
		  a.join_reason, a.qualification_text,
		  a.has_driving_licence, a.was_past_member,
		  a.timezone_country, a.punished_before, a.knows_faction_rules,
		  a.reviewed_by,
		  ru.username AS reviewed_by_username,
		  a.reviewed_at,
		  a.review_note,
		  a.created_at, a.updated_at
		FROM faction_applications a
		JOIN users u ON u.id = a.user_id
		LEFT JOIN users ru ON ru.id = a.reviewed_by
		WHERE a.faction_id = $1
		ORDER BY a.created_at DESC
		LIMIT 50
	`, factionID)

	if err != nil {
		respondError(w, "Database error", http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	out := make([]Item, 0)
	for rows.Next() {
		var it Item
		// ← ORDEM EXATA DO SELECT!
		if err := rows.Scan(
			&it.ID, &it.FactionID, &it.UserID,
			&it.Username, &it.AvatarURL,
			&it.Status,
			&it.FullName, &it.PhoneNumber, &it.ResidenceLocation,
			&it.JoinReason, &it.QualificationText,
			&it.HasDrivingLicence, &it.WasPastMember,
			&it.TimezoneCountry, &it.PunishedBefore, &it.KnowsFactionRules,
			&it.ReviewedBy,
			&it.ReviewedByUsername, // ← AQUI
			&it.ReviewedAt,
			&it.ReviewNote,
			&it.CreatedAt, &it.UpdatedAt,
		); err == nil {
			out = append(out, it)
		}
	}

	respondJSON(w, http.StatusOK, map[string]any{
		"success":      true,
		"applications": out,
	})
}

// POST /factions/:id/applications (LOGGED IN, ONLY LEGAL/GOV/DEPT)
func (h *FactionHandler) CreateFactionApplication(w http.ResponseWriter, r *http.Request) {
	val := r.Context().Value("user_id")
	userID, ok := val.(uuid.UUID)
	if !ok {
		respondError(w, "unauthorized", http.StatusUnauthorized)
		return
	}

	vars := mux.Vars(r)
	factionID, err := uuid.Parse(vars["id"])
	if err != nil {
		respondError(w, "Invalid faction id", http.StatusBadRequest)
		return
	}

	// check faction type
	var fType string
	err = h.DB.QueryRow(`SELECT type FROM factions WHERE id=$1`, factionID).Scan(&fType)
	if err != nil {
		respondError(w, "Faction not found", http.StatusNotFound)
		return
	}
	if !isLegalFactionType(fType) {
		respondError(w, "Applications are only open for legal factions", http.StatusForbidden)
		return
	}

	var body struct {
		FullName        string `json:"full_name"`
		PhoneNumber     string `json:"phone_number"`
		Location        string `json:"location"`
		TimezoneCountry string `json:"timezone_country"`
		WhyJoin         string `json:"why_join"`
		Qualification   string `json:"qualification"`
		DrivingLicense  bool   `json:"driving_license"`
		PastMember      bool   `json:"past_member"`
		PunishedBefore  bool   `json:"punished_before"`
		KnowsRules      bool   `json:"knows_rules"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		respondError(w, "Invalid body", http.StatusBadRequest)
		return
	}

	if strings.TrimSpace(body.FullName) == "" ||
		strings.TrimSpace(body.PhoneNumber) == "" ||
		strings.TrimSpace(body.Location) == "" ||
		strings.TrimSpace(body.TimezoneCountry) == "" ||
		strings.TrimSpace(body.WhyJoin) == "" ||
		strings.TrimSpace(body.Qualification) == "" {
		respondError(w, "All fields are required", http.StatusBadRequest)
		return
	}

	if wordCount(body.Qualification) < 60 {
		respondError(w, "Qualification must be at least 60 words", http.StatusBadRequest)
		return
	}

	// optional: prevent multiple pending apps from same user
	var exists bool
	_ = h.DB.QueryRow(`
		SELECT EXISTS(
			SELECT 1 FROM faction_applications
			WHERE faction_id=$1 AND user_id=$2 AND status='pending'
		)
	`, factionID, userID).Scan(&exists)
	if exists {
		respondError(w, "You already have a pending application", http.StatusBadRequest)
		return
	}

	var appID uuid.UUID
	err = h.DB.QueryRow(`
		INSERT INTO faction_applications (
			faction_id, user_id,
			full_name, phone_number, location, timezone_country,
			why_join, qualification,
			driving_license, past_member, punished_before, knows_rules,
			status
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,'pending')
		RETURNING id
	`, factionID, userID,
		body.FullName, body.PhoneNumber, body.Location, body.TimezoneCountry,
		body.WhyJoin, body.Qualification,
		body.DrivingLicense, body.PastMember, body.PunishedBefore, body.KnowsRules,
	).Scan(&appID)
	if err != nil {
		respondError(w, "Database error", http.StatusInternalServerError)
		return
	}

	respondJSON(w, http.StatusOK, map[string]any{"application_id": appID, "success": true})
}

func (h *FactionHandler) SubmitFactionApplication(w http.ResponseWriter, r *http.Request) {
	actorVal := r.Context().Value("user_id")
	actorID, ok := actorVal.(uuid.UUID)
	if !ok {
		respondError(w, "unauthorized", http.StatusUnauthorized)
		return
	}

	vars := mux.Vars(r)
	factionID, err := uuid.Parse(vars["id"])
	if err != nil {
		respondError(w, "Invalid faction id", http.StatusBadRequest)
		return
	}

	// Só legal/government/department aceita
	var fType string
	if err := h.DB.QueryRow(`SELECT type FROM factions WHERE id=$1`, factionID).Scan(&fType); err != nil {
		respondError(w, "Faction not found", http.StatusNotFound)
		return
	}
	if !isLegalFactionType(strings.ToLower(fType)) {
		respondError(w, "Applications disabled for this faction", http.StatusBadRequest)
		return
	}

	var body struct {
		FullName          string `json:"full_name"`
		PhoneNumber       string `json:"phone_number"`
		ResidenceLocation string `json:"residence_location"`
		JoinReason        string `json:"join_reason"`
		QualificationText string `json:"qualification_text"`
		HasDrivingLicence bool   `json:"has_driving_licence"`
		WasPastMember     bool   `json:"was_past_member"`
		TimezoneCountry   string `json:"timezone_country"`
		PunishedBefore    bool   `json:"punished_before"`
		KnowsFactionRules bool   `json:"knows_faction_rules"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)

	// validar obrigatórios (NOT NULL)
	trim := func(s string) string { return strings.TrimSpace(s) }

	if trim(body.FullName) == "" ||
		trim(body.PhoneNumber) == "" ||
		trim(body.ResidenceLocation) == "" ||
		trim(body.JoinReason) == "" ||
		trim(body.QualificationText) == "" ||
		trim(body.TimezoneCountry) == "" {
		respondError(w, "All fields are required", http.StatusBadRequest)
		return
	}

	if countWords(body.QualificationText) < 60 {
		respondError(w, "Qualification must be at least 60 words", http.StatusBadRequest)
		return
	}

	_, err = h.DB.Exec(`
  INSERT INTO faction_applications (
			faction_id, user_id,
			full_name, phone_number,
			residence_location, join_reason, qualification_text,
			has_driving_licence, was_past_member,
			timezone_country, punished_before, knows_faction_rules,
			status, created_at, updated_at
		  )
		  VALUES (
			$1, $2,
			$3, $4,
			$5, $6, $7,
			$8, $9,
			$10, $11, $12,
			'pending', NOW(), NOW()
		  )
		  ON CONFLICT (faction_id, user_id) DO UPDATE SET
			full_name=EXCLUDED.full_name,
			phone_number=EXCLUDED.phone_number,
			residence_location=EXCLUDED.residence_location,
			join_reason=EXCLUDED.join_reason,
			qualification_text=EXCLUDED.qualification_text,
			has_driving_licence=EXCLUDED.has_driving_licence,
			was_past_member=EXCLUDED.was_past_member,
			timezone_country=EXCLUDED.timezone_country,
			punished_before=EXCLUDED.punished_before,
			knows_faction_rules=EXCLUDED.knows_faction_rules,
			status='pending',
			reviewed_by=NULL,
			reviewed_at=NULL,
			review_note=NULL,
			updated_at=NOW()
		`, factionID, actorID,
		trim(body.FullName), trim(body.PhoneNumber), trim(body.ResidenceLocation),
		trim(body.JoinReason), strings.TrimSpace(body.QualificationText),
		body.HasDrivingLicence, body.WasPastMember,
		trim(body.TimezoneCountry), body.PunishedBefore, body.KnowsFactionRules,
	)
	if err != nil {
		log.Printf("❌ submit application db error: %v", err)
		respondError(w, err.Error(), http.StatusInternalServerError)
		return
	}

	respondJSON(w, http.StatusOK, map[string]any{"success": true})
}
func (h *FactionHandler) ReviewFactionApplication(w http.ResponseWriter, r *http.Request) {
	actorVal := r.Context().Value("user_id")
	actorID, ok := actorVal.(uuid.UUID)
	if !ok {
		respondError(w, "unauthorized", http.StatusUnauthorized)
		return
	}

	vars := mux.Vars(r)
	factionID, err := uuid.Parse(vars["id"])
	if err != nil {
		respondError(w, "Invalid faction id", http.StatusBadRequest)
		return
	}
	appID, err := uuid.Parse(vars["appId"])
	if err != nil {
		respondError(w, "Invalid application id", http.StatusBadRequest)
		return
	}

	var body struct {
		Action string `json:"action"` // "accept" | "reject"
		Note   string `json:"note"`   // opcional
	}
	_ = json.NewDecoder(r.Body).Decode(&body)

	action := strings.ToLower(strings.TrimSpace(body.Action))
	if action != "accept" && action != "reject" {
		respondError(w, "Invalid action (accept/reject)", http.StatusBadRequest)
		return
	}

	newStatus := "rejected"
	if action == "accept" {
		newStatus = "accepted"
	}

	// garantir que a app pertence à facção
	res, err := h.DB.Exec(`
		UPDATE faction_applications a
			SET
			  status = $1,
			  reviewed_by = $2,
			  reviewed_at = NOW(),
			  review_note = $3,
			  updated_at = NOW()
			WHERE a.id = $4 AND a.faction_id = $5
			RETURNING
			  a.status,
			  a.reviewed_by,
			  (SELECT username FROM users WHERE id = a.reviewed_by) AS reviewed_by_username,
			  a.reviewed_at,
			  a.review_note;
	`, newStatus, actorID, strings.TrimSpace(body.Note), appID, factionID)

	if err != nil {
		respondError(w, "Database error", http.StatusInternalServerError)
		return
	}

	affected, _ := res.RowsAffected()
	if affected == 0 {
		respondError(w, "Application not found", http.StatusNotFound)
		return
	}

	respondJSON(w, http.StatusOK, map[string]any{
		"success": true,
		"status":  newStatus,
	})
}
