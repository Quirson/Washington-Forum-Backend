package handlers

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"forum-backend/pkg/helpers"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
	"github.com/lib/pq"
)

type ApplicationHandler struct {
	DB *sql.DB
}

// ============================
// CONFIG
// ============================
const ManagerMinPriority = 950

// ============================
// TYPES
// ============================

type FormField struct {
	Name        string `json:"name"`
	Type        string `json:"type"` // text, textarea, select, checkbox, file
	Label       string `json:"label"`
	Required    bool   `json:"required"`
	Placeholder string `json:"placeholder,omitempty"`
	Options     []struct {
		Value string `json:"value"`
		Label string `json:"label"`
	} `json:"options,omitempty"`
	Validation struct {
		MinLength int `json:"min_length,omitempty"`
		MaxLength int `json:"max_length,omitempty"`
	} `json:"validation,omitempty"`
}

type attachmentRow struct {
	ID        uuid.UUID
	MediaID   uuid.UUID
	FieldName string
	CreatedAt time.Time
	URL       sql.NullString
	MimeType  sql.NullString
}

type submitPayload struct {
	Data        json.RawMessage     `json:"data"`
	Attachments map[string][]string `json:"attachments"`
	FactionID   *uuid.UUID          `json:"faction_id,omitempty"`
}

// ============================
// PERMISSIONS
// ============================

func (h *ApplicationHandler) getUserMaxPriority(userID uuid.UUID) int {
	var p int
	h.DB.QueryRow(`
		SELECT COALESCE(MAX(dr.priority), 0)
		FROM user_discord_roles udr
		JOIN discord_roles dr ON udr.role_id = dr.id
		WHERE udr.user_id = $1
	`, userID).Scan(&p)
	return p
}

func (h *ApplicationHandler) isManager(userID uuid.UUID) bool {
	return h.getUserMaxPriority(userID) >= ManagerMinPriority
}

// ============================
// HELPERS
// ============================

func parseFields(fieldsJSON json.RawMessage) []FormField {
	var fields []FormField
	_ = json.Unmarshal(fieldsJSON, &fields)
	return fields
}

func hasAttachment(payload map[string][]string, fieldName string) bool {
	ids, ok := payload[fieldName]
	return ok && len(ids) > 0
}

func (h *ApplicationHandler) validateRequiredFileFields(templateFields []FormField, attachments map[string][]string) error {
	for _, f := range templateFields {
		if f.Type == "file" && f.Required {
			if !hasAttachment(attachments, f.Name) {
				return fmt.Errorf("Campo obrigatório (arquivo): %s", f.Name)
			}
		}
	}
	return nil
}

func (h *ApplicationHandler) insertAttachments(tx *sql.Tx, submissionID uuid.UUID, attachments map[string][]string) error {
	if len(attachments) == 0 {
		return nil
	}

	for fieldName, mediaIDs := range attachments {
		for _, mid := range mediaIDs {
			mediaUUID, err := uuid.Parse(mid)
			if err != nil {
				return fmt.Errorf("media_id inválido (%s)", mid)
			}

			// garante que media existe
			var exists bool
			if err := tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM media WHERE id = $1)`, mediaUUID).Scan(&exists); err != nil {
				return err
			}
			if !exists {
				return fmt.Errorf("media_id não encontrado (%s)", mid)
			}

			_, err = tx.Exec(`
				INSERT INTO form_submission_attachments (submission_id, media_id, field_name)
				VALUES ($1, $2, $3)
			`, submissionID, mediaUUID, fieldName)
			if err != nil {
				return err
			}
		}
	}
	return nil
}

func (h *ApplicationHandler) getSubmissionAttachments(submissionID uuid.UUID) ([]map[string]interface{}, error) {
	rows, err := h.DB.Query(`
		SELECT 
			a.id, 
			a.media_id, 
			a.field_name, 
			a.created_at,
			COALESCE(m.thumbnail_path, m.filepath) as file_url,
			m.mime_type
		FROM form_submission_attachments a
		JOIN media m ON m.id = a.media_id
		WHERE a.submission_id = $1
		ORDER BY a.created_at ASC
	`, submissionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []map[string]interface{}

	for rows.Next() {
		var (
			id      uuid.UUID
			mediaID uuid.UUID
			field   string
			created time.Time
			fileURL string
			mime    string
		)

		if err := rows.Scan(&id, &mediaID, &field, &created, &fileURL, &mime); err != nil {
			continue
		}

		out = append(out, map[string]interface{}{
			"id":         id.String(),
			"media_id":   mediaID.String(),
			"field_name": field,
			"url":        fileURL, // ⭐⭐⭐⭐⭐ AQUI ESTA A MAGIA
			"mime_type":  mime,
			"created_at": created.Format("2006-01-02 15:04:05"),
		})
	}

	return out, nil
}

// ============================
// TEMPLATES (PUBLIC LIST)
// ============================

func (h *ApplicationHandler) GetFormTemplates(w http.ResponseWriter, r *http.Request) {
	userID := r.Context().Value("user_id")
	query := r.URL.Query()

	category := query.Get("category")
	activeOnly := query.Get("active_only") != "false"

	userPriority := 0
	if userID != nil {
		userPriority = h.getUserMaxPriority(userID.(uuid.UUID))
	}

	sqlQuery := `
		SELECT id, name, code, description, is_active, is_public,
		       min_role_priority, require_discord_linked, require_samp_linked,
		       allowed_faction_ids, fields, workflow, created_at, updated_at
		FROM form_templates
		WHERE 1=1
	`
	params := []interface{}{}
	paramCount := 1

	if activeOnly {
		sqlQuery += ` AND is_active = true`
	}

	// usuário só vê templates que ele pode submeter
	sqlQuery += fmt.Sprintf(" AND min_role_priority <= $%d", paramCount)
	params = append(params, userPriority)
	paramCount++

	if category != "" {
		sqlQuery += fmt.Sprintf(" AND code LIKE $%d", paramCount)
		params = append(params, category+"%")
		paramCount++
	}

	sqlQuery += " ORDER BY created_at DESC"

	rows, err := h.DB.Query(sqlQuery, params...)
	if err != nil {
		respondError(w, "Erro ao buscar templates", http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	var templates []map[string]interface{}
	for rows.Next() {
		var (
			id                   uuid.UUID
			name, code, desc     string
			isActive, isPublic   bool
			minRole              int
			reqDiscord, reqSamp  bool
			allowedFactions      []uuid.UUID
			fieldsJSON           json.RawMessage
			workflow             json.RawMessage
			createdAt, updatedAt time.Time
		)

		err := rows.Scan(
			&id, &name, &code, &desc, &isActive, &isPublic,
			&minRole, &reqDiscord, &reqSamp,
			pq.Array(&allowedFactions),
			&fieldsJSON, &workflow, &createdAt, &updatedAt,
		)
		if err != nil {
			continue
		}

		fields := parseFields(fieldsJSON)

		templates = append(templates, map[string]interface{}{
			"id":                     id.String(),
			"name":                   name,
			"code":                   code,
			"description":            desc,
			"is_active":              isActive,
			"is_public":              isPublic,
			"min_role_priority":      minRole,
			"require_discord_linked": reqDiscord,
			"require_samp_linked":    reqSamp,
			"fields":                 fields,
			"workflow":               workflow,
			"created_at":             createdAt.Format("2006-01-02 15:04:05"),
			"updated_at":             updatedAt.Format("2006-01-02 15:04:05"),
			"urls": map[string]string{
				"submit":             fmt.Sprintf("/api/v1/applications/%s/submit", code),
				"public_submissions": fmt.Sprintf("/api/v1/applications/public/%s/submissions", code),
			},
		})
	}

	respondJSON(w, http.StatusOK, map[string]interface{}{
		"success":   true,
		"count":     len(templates),
		"templates": templates,
		"filters": map[string]interface{}{
			"category":      category,
			"active_only":   activeOnly,
			"user_priority": userPriority,
		},
	})
}

// ============================
// SUBMIT
// ============================

func (h *ApplicationHandler) SubmitForm(w http.ResponseWriter, r *http.Request) {
	userID := r.Context().Value("user_id").(uuid.UUID)
	vars := mux.Vars(r)
	templateCode := vars["code"]

	var payload submitPayload
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		respondError(w, "Corpo da requisição inválido", http.StatusBadRequest)
		return
	}
	if payload.Attachments == nil {
		payload.Attachments = map[string][]string{}
	}

	var template struct {
		ID                   uuid.UUID
		Name                 string
		MinRolePriority      int
		RequireDiscordLinked bool
		RequireSAMPLinked    bool
		Fields               json.RawMessage
		IsPublic             bool
	}
	err := h.DB.QueryRow(`
		SELECT id, name, min_role_priority, require_discord_linked, require_samp_linked, fields, is_public
		FROM form_templates
		WHERE code = $1 AND is_active = true
	`, templateCode).Scan(
		&template.ID, &template.Name, &template.MinRolePriority,
		&template.RequireDiscordLinked, &template.RequireSAMPLinked,
		&template.Fields, &template.IsPublic,
	)
	if err == sql.ErrNoRows {
		respondError(w, "Template não encontrado ou inativo", http.StatusNotFound)
		return
	}
	if err != nil {
		respondError(w, "Erro ao buscar template", http.StatusInternalServerError)
		return
	}

	// Permissão pra submeter (priority)
	if h.getUserMaxPriority(userID) < template.MinRolePriority {
		respondError(w, "Permissões insuficientes para submeter", http.StatusForbidden)
		return
	}

	// Discord / SAMP linked
	// Discord / SAMP linked
	if template.RequireDiscordLinked {
		if !h.isDiscordLinked(userID) {
			respondError(w, "Discord account required. Please connect Discord in Settings.", http.StatusForbidden)
			return
		}
	}

	if template.RequireSAMPLinked {
		var linked bool
		h.DB.QueryRow("SELECT samp_name IS NOT NULL FROM users WHERE id = $1", userID).Scan(&linked)
		if !linked {
			respondError(w, "Samp Account Name Required", http.StatusForbidden)
			return
		}
	}

	// Validar required files
	fields := parseFields(template.Fields)
	if err := h.validateRequiredFileFields(fields, payload.Attachments); err != nil {
		respondError(w, err.Error(), http.StatusBadRequest)
		return
	}

	// Já tem submission pendente?
	var exists bool
	h.DB.QueryRow(`
		SELECT EXISTS(
			SELECT 1 FROM form_submissions
			WHERE template_id = $1 AND user_id = $2 AND status IN ('pending','under_review')
		)
	`, template.ID, userID).Scan(&exists)
	if exists {
		respondError(w, "Já existe uma submissão pendente/under_review para este formulário", http.StatusConflict)
		return
	}

	tx, err := h.DB.Begin()
	if err != nil {
		respondError(w, "Erro ao iniciar transação", http.StatusInternalServerError)
		return
	}
	defer tx.Rollback()

	submissionID := uuid.New()
	_, err = tx.Exec(`
		INSERT INTO form_submissions (id, template_id, user_id, data, status, created_at, updated_at)
		VALUES ($1, $2, $3, $4, 'pending', NOW(), NOW())
	`, submissionID, template.ID, userID, payload.Data)
	if err != nil {
		respondError(w, "Erro ao criar submissão", http.StatusInternalServerError)
		return
	}

	// anexos
	if err := h.insertAttachments(tx, submissionID, payload.Attachments); err != nil {
		respondError(w, "Erro ao anexar arquivos: "+err.Error(), http.StatusBadRequest)
		return
	}

	if err := tx.Commit(); err != nil {
		respondError(w, "Erro ao finalizar transação", http.StatusInternalServerError)
		return
	}

	respondJSON(w, http.StatusCreated, map[string]interface{}{
		"success": true,
		"message": "Formulário enviado com sucesso",
		"submission": map[string]interface{}{
			"id":            submissionID.String(),
			"template_id":   template.ID.String(),
			"template_name": template.Name,
			"is_public":     template.IsPublic,
			"status":        "pending",
			"review_url":    fmt.Sprintf("/api/v1/applications/submissions/%s", submissionID),
		},
	})
}

// ============================
// VIEW SUBMISSION (PROTECTED) - regras: dono OR manager OR (is_public)
// ============================

func (h *ApplicationHandler) GetSubmission(w http.ResponseWriter, r *http.Request) {
	userID := r.Context().Value("user_id").(uuid.UUID)
	submissionID := mux.Vars(r)["id"]

	var (
		id, templateID, authorID uuid.UUID
		data                     json.RawMessage
		status                   string
		reviewedAt               *time.Time
		reviewNotes              sql.NullString
		decisionReason           sql.NullString
		createdAt, updatedAt     time.Time
		templateName             string
		username                 string
		avatarURL                string
		isPublic                 bool
		templateCode             string
		templateFields           json.RawMessage
		reviewerID               *uuid.UUID
		reviewerUsername         sql.NullString
		reviewerAvatar           sql.NullString
	)

	err := h.DB.QueryRow(`
			SELECT fs.id, fs.template_id, fs.user_id, fs.data, fs.status,
				   fs.reviewed_by, fs.reviewed_at, fs.review_notes, fs.decision_reason,
				   fs.created_at, fs.updated_at,
				   ft.name, ft.code, ft.fields, ft.is_public,
				   u.username, COALESCE(u.avatar_url,''),
				   ru.id, ru.username, COALESCE(ru.avatar_url,'')
			FROM form_submissions fs
			JOIN form_templates ft ON fs.template_id = ft.id
			JOIN users u ON fs.user_id = u.id
			LEFT JOIN users ru ON ru.id = fs.reviewed_by
			WHERE fs.id = $1::uuid
	`, submissionID).Scan(
		&id, &templateID, &authorID, &data, &status,
		&reviewerID, &reviewedAt, &reviewNotes, &decisionReason,
		&createdAt, &updatedAt,
		&templateName, &templateCode, &templateFields, &isPublic,
		&username, &avatarURL,
		&reviewerID, &reviewerUsername, &reviewerAvatar,
	)

	if err == sql.ErrNoRows {
		respondError(w, "Submissão não encontrada", http.StatusNotFound)
		return
	}
	if err != nil {
		respondError(w, "Erro ao buscar submissão", http.StatusInternalServerError)
		return
	}

	canView := false
	if userID == authorID {
		canView = true
	}
	if !canView && h.isManager(userID) {
		canView = true
	}
	if !canView && isPublic {
		canView = true // qualquer logado pode ver as públicas
	}

	if !canView {
		respondError(w, "Permissões insuficientes", http.StatusForbidden)
		return
	}

	attachments, _ := h.getSubmissionAttachments(id)
	var parsed map[string]interface{}
	_ = json.Unmarshal(data, &parsed)

	// ✅ parse fields do template pra FE renderizar inputs bonitos
	fieldsParsed := parseFields(templateFields)

	// ✅ reviewed_by_user
	var reviewedByUser interface{} = nil
	if reviewerID != nil && reviewerUsername.Valid {
		reviewedByUser = map[string]interface{}{
			"id":       reviewerID.String(),
			"username": reviewerUsername.String,
			"avatar": func() string {
				if reviewerAvatar.Valid {
					return reviewerAvatar.String
				}
				return ""
			}(),
		}
	}

	respondJSON(w, http.StatusOK, map[string]interface{}{
		"success": true,
		"submission": map[string]interface{}{
			"id":              id.String(),
			"template_id":     templateID.String(),
			"template_code":   templateCode, // ✅
			"template_fields": fieldsParsed,
			"template_name":   templateName,
			"is_public":       isPublic,
			"user": map[string]interface{}{
				"id":       authorID.String(),
				"username": username,
				"avatar":   avatarURL,
			},
			"data":             parsed,
			"attachments":      attachments,
			"status":           status,
			"reviewed_at":      reviewedAt,
			"reviewed_by_user": reviewedByUser,
			"review_notes": func() string {
				if reviewNotes.Valid {
					return reviewNotes.String
				}
				return ""
			}(),
			"decision_reason": func() string {
				if decisionReason.Valid {
					return decisionReason.String
				}
				return ""
			}(),
			"created_at":  createdAt.Format("2006-01-02 15:04:05"),
			"updated_at":  updatedAt.Format("2006-01-02 15:04:05"),
			"created_ago": helpers.TimeSince(createdAt),
			"can_review":  h.isManager(userID) && userID != authorID,
		},
	})
}

// ============================
// PUBLIC LIST + PUBLIC GET (sem login)
// ============================

func (h *ApplicationHandler) GetPublicTemplateSubmissions(w http.ResponseWriter, r *http.Request) {
	code := mux.Vars(r)["code"]

	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if page < 1 {
		page = 1
	}
	if limit < 1 || limit > 50 {
		limit = 20
	}
	offset := (page - 1) * limit

	// garante template público
	var templateID uuid.UUID
	var templateName string
	err := h.DB.QueryRow(`
		SELECT id, name FROM form_templates
		WHERE code = $1 AND is_public = true AND is_active = true
	`, code).Scan(&templateID, &templateName)
	if err == sql.ErrNoRows {
		respondError(w, "Template não encontrado ou não é público", http.StatusNotFound)
		return
	}
	if err != nil {
		respondError(w, "Erro ao buscar template", http.StatusInternalServerError)
		return
	}

	// count
	var total int
	h.DB.QueryRow(`
		SELECT COUNT(*)
		FROM form_submissions fs
		WHERE fs.template_id = $1
	`, templateID).Scan(&total)

	rows, err := h.DB.Query(`
		SELECT fs.id, fs.status, fs.created_at,
			   u.username, COALESCE(u.avatar_url,'')
		FROM form_submissions fs
		JOIN users u ON u.id = fs.user_id
		WHERE fs.template_id = $1
		ORDER BY fs.created_at DESC
		LIMIT $2 OFFSET $3
	`, templateID, limit, offset)
	if err != nil {
		respondError(w, "Erro ao buscar submissões", http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	var list []map[string]interface{}
	for rows.Next() {
		var id uuid.UUID
		var status string
		var createdAt time.Time
		var username, avatar string
		if err := rows.Scan(&id, &status, &createdAt, &username, &avatar); err != nil {
			continue
		}
		list = append(list, map[string]interface{}{
			"id":          id.String(),
			"status":      status,
			"created_at":  createdAt.Format("2006-01-02 15:04:05"),
			"created_ago": helpers.TimeSince(createdAt),
			"user": map[string]interface{}{
				"username": username,
				"avatar":   avatar,
			},
			"url": fmt.Sprintf("/api/v1/applications/public/submissions/%s", id.String()),
		})
	}

	respondJSON(w, http.StatusOK, map[string]interface{}{
		"success": true,
		"template": map[string]interface{}{
			"code": code,
			"name": templateName,
		},
		"submissions": list,
		"pagination": map[string]interface{}{
			"page":     page,
			"limit":    limit,
			"total":    total,
			"pages":    (total + limit - 1) / limit,
			"has_more": offset+len(list) < total,
		},
	})
}

func (h *ApplicationHandler) GetPublicSubmission(w http.ResponseWriter, r *http.Request) {
	submissionID := mux.Vars(r)["id"]

	var (
		id, templateID, authorID uuid.UUID
		data                     json.RawMessage
		status                   string
		createdAt                time.Time
		templateName             string
		templateCode             string
		templateFields           json.RawMessage
		isPublic                 bool
		username                 string
		avatar                   string
	)

	err := h.DB.QueryRow(`
		SELECT 
			fs.id, fs.template_id, fs.user_id, fs.data, fs.status, fs.created_at,
			ft.name, ft.code, ft.fields, ft.is_public,
			u.username, COALESCE(u.avatar_url,'')
		FROM form_submissions fs
		JOIN form_templates ft ON ft.id = fs.template_id
		JOIN users u ON u.id = fs.user_id
		WHERE fs.id = $1::uuid
	`, submissionID).Scan(
		&id, &templateID, &authorID, &data, &status, &createdAt,
		&templateName, &templateCode, &templateFields, &isPublic,
		&username, &avatar,
	)

	if err == sql.ErrNoRows {
		respondError(w, "Submissão não encontrada", http.StatusNotFound)
		return
	}
	if err != nil {
		respondError(w, "Erro ao buscar submissão", http.StatusInternalServerError)
		return
	}

	if !isPublic {
		respondError(w, "Submissão não é pública", http.StatusForbidden)
		return
	}

	var parsed map[string]interface{}
	_ = json.Unmarshal(data, &parsed)

	fieldsParsed := parseFields(templateFields)

	attachments, _ := h.getSubmissionAttachments(id)

	respondJSON(w, http.StatusOK, map[string]interface{}{
		"success": true,
		"submission": map[string]interface{}{
			"id":              id.String(),
			"template_id":     templateID.String(),
			"template_name":   templateName,
			"template_code":   templateCode, // ⭐
			"template_fields": fieldsParsed, // ⭐⭐⭐⭐⭐
			"is_public":       true,

			"user": map[string]interface{}{
				"id":       authorID.String(),
				"username": username,
				"avatar":   avatar,
			},

			"data":        parsed,
			"attachments": attachments,
			"status":      status,
			"created_at":  createdAt.Format("2006-01-02 15:04:05"),
			"created_ago": helpers.TimeSince(createdAt),
		},
	})
}

// ============================
// MANAGER: pending reviews + review
// ============================

func (h *ApplicationHandler) GetPendingReviews(w http.ResponseWriter, r *http.Request) {
	reviewerID := r.Context().Value("user_id").(uuid.UUID)
	if !h.isManager(reviewerID) {
		respondError(w, "Apenas managers podem ver pendentes", http.StatusForbidden)
		return
	}

	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if page < 1 {
		page = 1
	}
	if limit < 1 || limit > 100 {
		limit = 20
	}
	offset := (page - 1) * limit

	templateCode := r.URL.Query().Get("template")

	base := `
		FROM form_submissions fs
		JOIN form_templates ft ON ft.id = fs.template_id
		JOIN users u ON u.id = fs.user_id
		WHERE fs.status IN ('pending','under_review')
	`

	params := []interface{}{}
	where := ""
	pc := 1

	if templateCode != "" {
		where += fmt.Sprintf(" AND ft.code = $%d", pc)
		params = append(params, templateCode)
		pc++
	}

	countQ := "SELECT COUNT(*) " + base + where
	var total int
	_ = h.DB.QueryRow(countQ, params...).Scan(&total)

	listQ := `
		SELECT fs.id, fs.status, fs.created_at,
		       ft.name, ft.code, ft.is_public,
		       u.username, COALESCE(u.avatar_url,'')
	` + base + where + fmt.Sprintf(" ORDER BY fs.created_at DESC LIMIT $%d OFFSET $%d", pc, pc+1)

	params = append(params, limit, offset)

	rows, err := h.DB.Query(listQ, params...)
	if err != nil {
		respondError(w, "Erro ao buscar pendentes", http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	var items []map[string]interface{}
	for rows.Next() {
		var id uuid.UUID
		var status string
		var createdAt time.Time
		var tName, tCode string
		var isPublic bool
		var username, avatar string

		if err := rows.Scan(&id, &status, &createdAt, &tName, &tCode, &isPublic, &username, &avatar); err != nil {
			continue
		}

		items = append(items, map[string]interface{}{
			"id":          id.String(),
			"status":      status,
			"created_at":  createdAt.Format("2006-01-02 15:04:05"),
			"created_ago": helpers.TimeSince(createdAt),
			"template": map[string]interface{}{
				"name":      tName,
				"code":      tCode,
				"is_public": isPublic,
			},
			"user": map[string]interface{}{
				"username": username,
				"avatar":   avatar,
			},
			"urls": map[string]string{
				"self":   fmt.Sprintf("/api/v1/applications/submissions/%s", id.String()),
				"review": fmt.Sprintf("/api/v1/applications/submissions/%s/review", id.String()),
			},
		})
	}

	respondJSON(w, http.StatusOK, map[string]interface{}{
		"success":     true,
		"submissions": items,
		"pagination": map[string]interface{}{
			"page":     page,
			"limit":    limit,
			"total":    total,
			"pages":    (total + limit - 1) / limit,
			"has_more": offset+len(items) < total,
		},
	})
}

func (h *ApplicationHandler) ReviewSubmission(w http.ResponseWriter, r *http.Request) {
	reviewerID := r.Context().Value("user_id").(uuid.UUID)
	if !h.isManager(reviewerID) {
		respondError(w, "Only Manager can Review", http.StatusForbidden)
		return
	}

	submissionID := mux.Vars(r)["id"]

	var reviewData struct {
		Status         string `json:"status"` // under_review, approved, rejected
		ReviewNotes    string `json:"review_notes"`
		DecisionReason string `json:"decision_reason,omitempty"`
	}
	if err := json.NewDecoder(r.Body).Decode(&reviewData); err != nil {
		respondError(w, "Corpo inválido", http.StatusBadRequest)
		return
	}

	valid := map[string]bool{"under_review": true, "approved": true, "rejected": true}
	if !valid[reviewData.Status] {
		respondError(w, "Ivalid Status", http.StatusBadRequest)
		return
	}

	var authorID uuid.UUID
	var currentStatus string
	err := h.DB.QueryRow(`
		SELECT user_id, status FROM form_submissions WHERE id = $1::uuid
	`, submissionID).Scan(&authorID, &currentStatus)

	if err == sql.ErrNoRows {
		respondError(w, "Submission not found", http.StatusNotFound)
		return
	}
	if err != nil {
		respondError(w, "Error Trying to Find the Submission", http.StatusInternalServerError)
		return
	}
	if reviewerID == authorID {
		respondError(w, "You Cant Review your Own Submission", http.StatusForbidden)
		return
	}
	if currentStatus == "approved" || currentStatus == "rejected" {
		respondError(w, "Submission Already handled", http.StatusConflict)
		return
	}

	now := time.Now()
	_, err = h.DB.Exec(`
		UPDATE form_submissions
		SET status = $1, reviewed_by = $2, reviewed_at = $3,
		    review_notes = $4, decision_reason = $5, updated_at = $3
		WHERE id = $6::uuid
	`, reviewData.Status, reviewerID, now, reviewData.ReviewNotes, reviewData.DecisionReason, submissionID)

	if err != nil {
		respondError(w, "Error updating revision", http.StatusInternalServerError)
		return
	}

	respondJSON(w, http.StatusOK, map[string]interface{}{
		"success": true,
		"message": "Revisão feita",
		"review": map[string]interface{}{
			"submission_id": submissionID,
			"reviewed_by":   reviewerID.String(),
			"reviewed_at":   now.Format(time.RFC3339),
			"status":        reviewData.Status,
		},
	})
}
func CORSMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {

		origin := r.Header.Get("Origin")
		if origin == "" {
			origin = "http://localhost:3000"
		}

		w.Header().Set("Access-Control-Allow-Origin", origin)
		w.Header().Set("Vary", "Origin")
		w.Header().Set("Access-Control-Allow-Credentials", "true")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization, X-Requested-With, Accept, Origin")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS, PATCH")
		w.Header().Set("Access-Control-Expose-Headers", "Authorization")
		w.Header().Set("Access-Control-Max-Age", "86400")

		// ✅ PRE-FLIGHT
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent) // 204
			return
		}

		next.ServeHTTP(w, r)
	})
}
func (h *ApplicationHandler) ListMySubmissions(w http.ResponseWriter, r *http.Request) {
	userID, ok := r.Context().Value("user_id").(uuid.UUID)
	if !ok {
		respondError(w, "Authentication required", http.StatusUnauthorized)
		return
	}

	// pagination
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if page <= 0 {
		page = 1
	}
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	offset := (page - 1) * limit

	// optional status filter: ?status=pending,under_review
	statusParam := strings.TrimSpace(r.URL.Query().Get("status"))
	var statuses []string
	if statusParam != "" {
		parts := strings.Split(statusParam, ",")
		for _, p := range parts {
			s := strings.TrimSpace(p)
			if s != "" {
				statuses = append(statuses, s)
			}
		}
	}

	// count
	countQuery := `SELECT COUNT(*) FROM form_submissions WHERE user_id = $1`
	args := []interface{}{userID}
	if len(statuses) > 0 {
		countQuery += ` AND status = ANY($2)`
		args = append(args, pq.Array(statuses))
	}

	var total int
	if err := h.DB.QueryRow(countQuery, args...).Scan(&total); err != nil {
		respondError(w, "Failed to count submissions", http.StatusInternalServerError)
		return
	}

	// list
	listQuery := `
        SELECT 
            s.id::text,
            s.status,
            s.created_at,
            s.reviewed_at,
            s.review_notes,
            s.decision_reason,
            t.name as template_name,
            t.code as template_code
        FROM form_submissions s
        JOIN form_templates t ON t.id = s.template_id
        WHERE s.user_id = $1
    `
	args2 := []interface{}{userID}
	if len(statuses) > 0 {
		listQuery += ` AND s.status = ANY($2)`
		args2 = append(args2, pq.Array(statuses))
		listQuery += ` ORDER BY s.created_at DESC LIMIT $3 OFFSET $4`
		args2 = append(args2, limit, offset)
	} else {
		listQuery += ` ORDER BY s.created_at DESC LIMIT $2 OFFSET $3`
		args2 = append(args2, limit, offset)
	}

	rows, err := h.DB.Query(listQuery, args2...)
	if err != nil {
		respondError(w, "Failed to list submissions", http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	submissions := []map[string]interface{}{}
	for rows.Next() {
		var id, status, templateName, templateCode string
		var createdAt time.Time
		var reviewedAt sql.NullTime
		var reviewNotes, decisionReason sql.NullString

		if err := rows.Scan(&id, &status, &createdAt, &reviewedAt, &reviewNotes, &decisionReason, &templateName, &templateCode); err != nil {
			continue
		}

		item := map[string]interface{}{
			"id":              id,
			"status":          status,
			"created_at":      createdAt.Format("2006-01-02 15:04:05"),
			"template_name":   templateName,
			"template_code":   templateCode,
			"review_notes":    "",
			"decision_reason": "",
		}

		if reviewedAt.Valid {
			item["reviewed_at"] = reviewedAt.Time.Format("2006-01-02 15:04:05")
		} else {
			item["reviewed_at"] = nil
		}
		if reviewNotes.Valid {
			item["review_notes"] = reviewNotes.String
		}
		if decisionReason.Valid {
			item["decision_reason"] = decisionReason.String
		}

		submissions = append(submissions, item)
	}

	pages := 0
	if total > 0 {
		pages = (total + limit - 1) / limit
	}

	respondJSON(w, http.StatusOK, map[string]interface{}{
		"success": true,
		"pagination": map[string]interface{}{
			"page":     page,
			"limit":    limit,
			"total":    total,
			"pages":    pages,
			"has_more": page < pages,
		},
		"submissions": submissions,
	})
}
func (h *ApplicationHandler) isDiscordLinked(userID uuid.UUID) bool {
	var discordID, discordUsername sql.NullString
	// Só preciso saber se tem discord_id OU discord_username
	err := h.DB.QueryRow(`
        SELECT discord_id, discord_username
        FROM users
        WHERE id = $1
    `, userID).Scan(&discordID, &discordUsername)
	if err != nil {
		return false
	}

	if discordID.Valid && strings.TrimSpace(discordID.String) != "" {
		return true
	}
	if discordUsername.Valid && strings.TrimSpace(discordUsername.String) != "" {
		return true
	}

	// Se tu sincronizas roles no DB, isto também conta como “linkado”
	var rolesCount int
	_ = h.DB.QueryRow(`SELECT COUNT(*) FROM user_discord_roles WHERE user_id = $1`, userID).Scan(&rolesCount)
	return rolesCount > 0
}
