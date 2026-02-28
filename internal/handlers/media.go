package handlers

import (
	"database/sql"
	"encoding/base64"
	"encoding/json"
	_ "encoding/json"
	"fmt"
	"forum-backend/pkg/helpers"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
	_ "github.com/lib/pq"
)

type MediaHandler struct {
	DB            *sql.DB
	UploadPath    string
	MaxUploadSize int64
}

func NewMediaHandler(db *sql.DB) *MediaHandler {
	uploadPath := "uploads"
	if _, err := os.Stat(uploadPath); os.IsNotExist(err) {
		os.MkdirAll(uploadPath, 0755)
	}

	return &MediaHandler{
		DB:            db,
		UploadPath:    uploadPath,
		MaxUploadSize: 10 * 1024 * 1024, // 10MB
	}
}

// Adicione isto ao seu media_handler.go existente

// UploadBase64Image - Recebe imagem em base64 e salva
// UploadBase64Image - Recebe imagem em base64 e retorna base64
func (h *MediaHandler) UploadBase64Image(w http.ResponseWriter, r *http.Request) {
	userID := r.Context().Value("user_id").(uuid.UUID)

	var data struct {
		Image  string `json:"image"`
		Base64 string `json:"base64"`
		Data   string `json:"data"`
		Type   string `json:"type"`
	}

	if err := json.NewDecoder(r.Body).Decode(&data); err != nil {
		respondError(w, "Invalid request body", http.StatusBadRequest)
		return
	}

	// Se o frontend enviar com data: prefix, remover
	base64Data := data.Image
	if base64Data == "" {
		base64Data = data.Base64
	}
	if base64Data == "" {
		base64Data = data.Data
	}
	if strings.TrimSpace(base64Data) == "" {
		respondError(w, "Missing base64 image", http.StatusBadRequest)
		return
	}
	mimeType := ""

	// Se começar com data:, extrair apenas o base64
	if strings.HasPrefix(base64Data, "data:") {
		parts := strings.Split(base64Data, ",")
		if len(parts) != 2 {
			respondError(w, "Invalid base64 format", http.StatusBadRequest)
			return
		}
		meta := parts[0] // "data:image/jpeg;base64"
		meta = strings.TrimPrefix(meta, "data:")
		mimeType = strings.Split(meta, ";")[0] // "image/jpeg"
		mimeType = strings.TrimPrefix(mimeType, "data:")
		base64Data = parts[1]
	}

	// Decodificar base64
	imageData, err := base64.StdEncoding.DecodeString(base64Data)
	if err != nil {
		respondError(w, "Error decoding image", http.StatusBadRequest)
		return
	}

	// Detectar tipo se não foi especificado
	if mimeType == "" {
		// Detectar pelo conteúdo
		contentType := http.DetectContentType(imageData)
		mimeType = contentType
	}

	// Validar que é imagem
	if !strings.HasPrefix(mimeType, "image/") {
		respondError(w, "Only images are allowed", http.StatusBadRequest)
		return
	}

	// ✅ RETORNAR BASE64 COMPLETO (data:image/...;base64,...)
	dataURL := "data:" + mimeType + ";base64," + base64.StdEncoding.EncodeToString(imageData)

	// Opcional: salvar no disco também
	var ext string
	switch mimeType {
	case "image/jpeg":
		ext = ".jpg"
	case "image/png":
		ext = ".png"
	case "image/gif":
		ext = ".gif"
	case "image/webp":
		ext = ".webp"
	default:
		ext = ".jpg"
	}

	// Salvar arquivo se quiser
	filename := fmt.Sprintf("%s_%d%s", userID.String(), time.Now().Unix(), ext)
	uploadDir := "./uploads"
	os.MkdirAll(uploadDir, 0755)
	filePath := filepath.Join(uploadDir, filename)
	os.WriteFile(filePath, imageData, 0644)
	// ✅ Inserir na tabela media (ESSENCIAL para usar em Applications)
	mediaID := uuid.New()

	// filepath no DB: usa o caminho público que o frontend vai usar
	publicPath := "/uploads/" + filename

	fileSize := int64(len(imageData))

	_, err = h.DB.Exec(`
		INSERT INTO media (id, user_id, filename, filepath, mime_type, file_size, is_public, uploaded_at)
		VALUES ($1, $2, $3, $4, $5, $6, true, NOW())
	`, mediaID, userID, filename, publicPath, mimeType, fileSize)

	if err != nil {
		respondError(w, "Erro ao salvar media no banco: "+err.Error(), http.StatusInternalServerError)
		return
	}

	respondJSON(w, http.StatusOK, map[string]interface{}{
		"success":  true,
		"message":  "Image uploaded successfully",
		"id":       mediaID.String(), // ✅ ESTE É O media_id válido
		"data_url": dataURL,
		"size":     len(imageData),
		"type":     mimeType,
		"url":      publicPath, // "/uploads/....png"
		"filename": filename,
	})
}

// UploadImage - Upload de imagem
func (h *MediaHandler) UploadImage(w http.ResponseWriter, r *http.Request) {
	userID := r.Context().Value("user_id").(uuid.UUID)

	// Verificar tamanho
	r.Body = http.MaxBytesReader(w, r.Body, h.MaxUploadSize)
	if err := r.ParseMultipartForm(h.MaxUploadSize); err != nil {
		respondError(w, "Arquivo muito grande (máximo 10MB)", http.StatusBadRequest)
		return
	}

	// Obter arquivo
	file, header, err := r.FormFile("file") // ✅ o frontend manda "file"
	if err != nil {
		file, header, err = r.FormFile("image") // fallback
		if err != nil {
			respondError(w, "Missing file field (use 'file')", http.StatusBadRequest)
			return
		}
	}
	if err != nil {
		respondError(w, "Erro ao obter arquivo", http.StatusBadRequest)
		return
	}
	defer file.Close()

	// Validar tipo de arquivo
	mimeType := header.Header.Get("Content-Type")
	if !strings.HasPrefix(mimeType, "image/") {
		respondError(w, "Apenas imagens são permitidas", http.StatusBadRequest)
		return
	}

	// Validar extensão
	ext := strings.ToLower(filepath.Ext(header.Filename))
	allowedExts := []string{".jpg", ".jpeg", ".png", ".gif", ".webp"}
	validExt := false
	for _, allowed := range allowedExts {
		if ext == allowed {
			validExt = true
			break
		}
	}
	if !validExt {
		respondError(w, "Formato de imagem não suportado", http.StatusBadRequest)
		return
	}

	// Criar nome único
	mediaID := uuid.New()
	filename := mediaID.String() + ext
	diskPath := filepath.Join(h.UploadPath, filename)
	publicPath := "/uploads/" + filename

	dst, err := os.Create(diskPath)

	// Criar arquivo
	if err != nil {
		respondError(w, "Erro ao salvar arquivo", http.StatusInternalServerError)
		return
	}
	defer dst.Close()

	// Copiar arquivo
	if _, err := io.Copy(dst, file); err != nil {
		respondError(w, "Erro ao salvar arquivo", http.StatusInternalServerError)
		return
	}

	// Obter metadados (opcional)
	fileSize := header.Size

	// Salvar no banco
	_, err = h.DB.Exec(`
		  INSERT INTO media (id, user_id, filename, filepath, mime_type, file_size, is_public, uploaded_at)
		  VALUES ($1,$2,$3,$4,$5,$6,true,NOW())
	`, mediaID, userID, header.Filename, publicPath, mimeType, fileSize)

	if err != nil {
		os.Remove(publicPath) // Limpar arquivo se erro no banco
		respondError(w, "Erro ao salvar metadados", http.StatusInternalServerError)
		return
	}

	// URL pública
	publicURL := fmt.Sprintf("/uploads/%s", filename)

	respondJSON(w, http.StatusCreated, map[string]interface{}{
		"success": true,
		"message": "Imagem enviada com sucesso",
		"media": map[string]interface{}{
			"id":          mediaID.String(),
			"filename":    header.Filename,
			"url":         publicURL,
			"mime_type":   mimeType,
			"file_size":   fileSize,
			"uploaded_at": time.Now().Format(time.RFC3339),
		},
	})
}

// GetUserMedia - Obter mídia do usuário
func (h *MediaHandler) GetUserMedia(w http.ResponseWriter, r *http.Request) {
	userID := r.Context().Value("user_id").(uuid.UUID)
	query := r.URL.Query()

	page, _ := strconv.Atoi(query.Get("page"))
	limit, _ := strconv.Atoi(query.Get("limit"))

	if page < 1 {
		page = 1
	}
	if limit < 1 || limit > 100 {
		limit = 20
	}
	offset := (page - 1) * limit

	rows, err := h.DB.Query(`
        SELECT id, filename, filepath, mime_type, file_size, uploaded_at
        FROM media
        WHERE user_id = $1
        ORDER BY uploaded_at DESC
        LIMIT $2 OFFSET $3
    `, userID, limit, offset)

	if err != nil {
		respondError(w, "Erro ao buscar mídia", http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	var mediaList []map[string]interface{}
	for rows.Next() {
		var media struct {
			ID         uuid.UUID `json:"id"`
			Filename   string    `json:"filename"`
			Filepath   string    `json:"filepath"`
			MimeType   string    `json:"mime_type"`
			FileSize   int64     `json:"file_size"`
			UploadedAt time.Time `json:"uploaded_at"`
		}

		err := rows.Scan(&media.ID, &media.Filename, &media.Filepath,
			&media.MimeType, &media.FileSize, &media.UploadedAt)
		if err != nil {
			continue
		}

		// URL pública
		filename := filepath.Base(media.Filepath)
		publicURL := fmt.Sprintf("/uploads/%s", filename)

		mediaList = append(mediaList, map[string]interface{}{
			"id":           media.ID.String(),
			"filename":     media.Filename,
			"url":          publicURL,
			"mime_type":    media.MimeType,
			"file_size":    media.FileSize,
			"uploaded_at":  media.UploadedAt.Format("2006-01-02 15:04:05"),
			"uploaded_ago": helpers.TimeSince(media.UploadedAt),
		})
	}

	// Contar total
	var total int
	h.DB.QueryRow("SELECT COUNT(*) FROM media WHERE user_id = $1", userID).Scan(&total)

	respondJSON(w, http.StatusOK, map[string]interface{}{
		"success": true,
		"media":   mediaList,
		"pagination": map[string]interface{}{
			"page":     page,
			"limit":    limit,
			"total":    total,
			"pages":    (total + limit - 1) / limit,
			"has_more": offset+len(mediaList) < total,
		},
	})
}

// DeleteMedia - Deletar mídia
func (h *MediaHandler) DeleteMedia(w http.ResponseWriter, r *http.Request) {
	userID := r.Context().Value("user_id").(uuid.UUID)
	vars := mux.Vars(r)
	mediaID := vars["id"]

	// Verificar se a mídia pertence ao usuário
	var filepath string
	err := h.DB.QueryRow(`
        SELECT filepath FROM media
        WHERE id = $1::uuid AND user_id = $2
    `, mediaID, userID).Scan(&filepath)

	if err == sql.ErrNoRows {
		respondError(w, "Mídia não encontrada ou não pertence ao usuário", http.StatusNotFound)
		return
	}

	// Iniciar transação
	tx, err := h.DB.Begin()
	if err != nil {
		respondError(w, "Erro ao iniciar transação", http.StatusInternalServerError)
		return
	}
	defer tx.Rollback()

	// Deletar do banco
	_, err = tx.Exec("DELETE FROM media WHERE id = $1", mediaID)
	if err != nil {
		respondError(w, "Erro ao deletar mídia", http.StatusInternalServerError)
		return
	}

	// Deletar arquivo físico
	if err := os.Remove(filepath); err != nil {
		// Logar erro mas continuar
		fmt.Printf("Aviso: Não foi possível deletar arquivo físico: %v\n", err)
	}

	// Deletar relações
	tx.Exec("DELETE FROM media_relations WHERE media_id = $1", mediaID)

	if err := tx.Commit(); err != nil {
		respondError(w, "Erro ao finalizar transação", http.StatusInternalServerError)
		return
	}

	respondJSON(w, http.StatusOK, map[string]interface{}{
		"success": true,
		"message": "Mídia deletada com sucesso",
	})
}
