package handlers

import (
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"

	"windshift/internal/blobstore"
	"windshift/internal/fileserve"
	"windshift/internal/markdown"
	"windshift/internal/repository"
	"windshift/internal/services"
	"windshift/internal/utils"
)

type PublicBoardHandler struct {
	boards       *services.PublicBoardService
	storage      *blobstore.Store
	availability services.PublicBoardAvailability
}

type staffBoardFilterKey struct{}
type portalBoardContextKey struct{}
type portalBoardContext struct {
	CollectionID     int
	AttachmentPrefix string
}

func NewPublicBoardHandler(boards *services.PublicBoardService, storage *blobstore.Store) *PublicBoardHandler {
	return &PublicBoardHandler{boards: boards, storage: storage}
}

func (h *PublicBoardHandler) SetAvailability(availability services.PublicBoardAvailability) {
	h.availability = availability
}

func (h *PublicBoardHandler) request(w http.ResponseWriter, r *http.Request, resource string) (services.PublicBoardRequest, bool) {
	req := services.PublicBoardRequest{Slug: r.PathValue("slug")}
	if h.availability != nil && !h.availability.PublicBoardsEnabled() {
		respondNotFound(w, r, "board")
		return req, false
	}
	if req.Slug == "" {
		respondNotFound(w, r, resource)
		return req, false
	}
	if placement, ok := r.Context().Value(portalBoardContextKey{}).(portalBoardContext); ok {
		req.PortalCollectionID = &placement.CollectionID
	}
	if restricted, _ := r.Context().Value(staffBoardFilterKey{}).(bool); restricted {
		user := utils.GetCurrentUser(r)
		if user == nil {
			respondNotFound(w, r, resource)
			return req, false
		}
		req.StaffUserID = &user.ID
	}
	return req, true
}

func rewriteBoardAttachmentURLs(r *http.Request, content, slug string) string {
	if placement, ok := r.Context().Value(portalBoardContextKey{}).(portalBoardContext); ok {
		return rewriteAttachmentURLs(content, requestContextPrefix(r), placement.AttachmentPrefix)
	}
	return rewriteAttachmentURLs(content, "", fmt.Sprintf("/api/public/board/%s/attachments/", slug))
}

func publicBoardError(w http.ResponseWriter, r *http.Request, resource string, err error) {
	if repository.IsNotFound(err) {
		respondNotFound(w, r, resource)
		return
	}
	respondInternalError(w, r, err)
}

func (h *PublicBoardHandler) GetPublicBoardItem(w http.ResponseWriter, r *http.Request) {
	req, ok := h.request(w, r, "item")
	if !ok {
		return
	}
	key := r.PathValue("key")
	lastDash := strings.LastIndex(key, "-")
	if lastDash <= 0 {
		respondNotFound(w, r, "item")
		return
	}
	number, err := strconv.Atoi(key[lastDash+1:])
	if err != nil || number <= 0 {
		respondNotFound(w, r, "item")
		return
	}
	detail, err := h.boards.Item(r.Context(), req, key, key[:lastDash], number)
	if err != nil {
		publicBoardError(w, r, "item", err)
		return
	}
	detail.Description = rewriteBoardAttachmentURLs(r, detail.Description, req.Slug)
	detail.Description, detail.DescriptionHTML, err = publicBoardMarkdown(detail.Description)
	if err != nil {
		respondInternalError(w, r, fmt.Errorf("render public item description: %w", err))
		return
	}
	for i := range detail.Comments {
		comment := &detail.Comments[i]
		comment.Content = rewriteBoardAttachmentURLs(r, comment.Content, req.Slug)
		comment.Content, comment.ContentHTML, err = publicBoardMarkdown(comment.Content)
		if err != nil {
			respondInternalError(w, r, fmt.Errorf("render public comment: %w", err))
			return
		}
	}
	respondJSONOK(w, detail)
}

// publicBoardText projects plain or markdown text for anonymous/public board
// readers. Internal page links degrade to their visible text and mention
// tokens lose embedded user ids.
func publicBoardText(content string) string {
	return markdown.StripMentionIDs(markdown.RewritePageLinksInMarkdown(content, func(int) (string, bool) {
		return "", false
	}))
}

// publicBoardMarkdown projects markdown for anonymous/public board readers.
// Both raw markdown and rendered HTML are scrubbed so alternate CommonMark link
// forms cannot retain an internal page destination.
func publicBoardMarkdown(content string) (raw, html string, err error) {
	raw = publicBoardText(content)
	html, err = markdown.Render(raw)
	if err != nil {
		return raw, "", err
	}
	html = markdown.RewritePageLinks(html, func(int) (string, bool) {
		return "", false
	})
	return raw, html, nil
}

func (h *PublicBoardHandler) GetPublicBoard(w http.ResponseWriter, r *http.Request) {
	req, ok := h.request(w, r, "board")
	if !ok {
		return
	}
	board, err := h.boards.Board(r.Context(), req)
	if err != nil {
		publicBoardError(w, r, "board", err)
		return
	}
	board.Collection.Description = publicBoardText(board.Collection.Description)
	respondJSONOK(w, board)
}

func (h *PublicBoardHandler) DownloadAttachment(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	req, ok := h.request(w, r, "attachment")
	if !ok {
		return
	}
	id, err := strconv.Atoi(r.PathValue("id"))
	if err != nil {
		respondNotFound(w, r, "attachment")
		return
	}
	attachment, err := h.boards.Attachment(r.Context(), req, id)
	if err != nil {
		publicBoardError(w, r, "attachment", err)
		return
	}
	file, err := h.storage.Open(r.Context(), attachment.FilePath)
	if err != nil {
		respondNotFound(w, r, "attachment")
		return
	}
	defer func() { _ = file.Close() }()
	w.Header().Set("Content-Type", attachment.MimeType)
	w.Header().Set("Content-Length", strconv.FormatInt(file.Size(), 10))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("X-Frame-Options", "DENY")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
	w.Header().Set("Content-Disposition", fileserve.ContentDisposition("inline", attachment.OriginalFilename))
	_, _ = io.Copy(w, file)
}
