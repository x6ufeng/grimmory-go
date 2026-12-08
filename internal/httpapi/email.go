package httpapi

import (
	"net/http"
	"path/filepath"
	"strings"

	"github.com/x6ufeng/grimmory-go/internal/mail"
	"github.com/x6ufeng/grimmory-go/internal/model"
	"github.com/x6ufeng/grimmory-go/internal/store"
)

func (s *Server) listEmailProviders(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	items, err := s.Store.ListEmailProviders(r.Context(), u.ID)
	if err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, 200, items)
}

func (s *Server) saveEmailProvider(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	if !u.Permissions.Admin && !u.Permissions.CanEmailBook {
		writeErr(w, 403, "Forbidden")
		return
	}
	var body struct {
		ID              int64  `json:"id"`
		Name            string `json:"name"`
		Host            string `json:"host"`
		Port            int    `json:"port"`
		Username        string `json:"username"`
		Password        string `json:"password"`
		FromAddress     string `json:"fromAddress"`
		Auth            *bool  `json:"auth"`
		AuthType        string `json:"authType"`
		StartTLS        *bool  `json:"startTls"`
		StartTLSLegacy  *bool  `json:"starttls"`
		Shared          bool   `json:"shared"`
		DefaultProvider *bool  `json:"defaultProvider"`
		IsDefault       bool   `json:"default"`
	}
	if err := readJSON(r, &body); err != nil || body.Host == "" || body.Name == "" {
		writeErr(w, 400, "name and host are required")
		return
	}
	if pathID, err := pathInt64(r, "id"); err == nil && pathID > 0 {
		body.ID = pathID
	}
	if body.Port == 0 {
		body.Port = 587
	}
	start := true
	if body.StartTLS != nil {
		start = *body.StartTLS
	} else if body.StartTLSLegacy != nil {
		start = *body.StartTLSLegacy
	}
	authEnabled := body.Username != ""
	if body.Auth != nil {
		authEnabled = *body.Auth
	} else if body.AuthType != "" {
		authEnabled = !strings.EqualFold(body.AuthType, "NONE") && !strings.EqualFold(body.AuthType, "false")
	}
	isDef := body.IsDefault
	if body.DefaultProvider != nil {
		isDef = *body.DefaultProvider
	}
	p, err := s.Store.SaveEmailProvider(r.Context(), u.ID, store.EmailProviderRow{
		EmailProvider: model.EmailProvider{
			ID: body.ID, Name: body.Name, Host: body.Host, Port: body.Port,
			Username: body.Username, FromAddress: body.FromAddress, Auth: authEnabled,
			StartTLS: start, Shared: body.Shared, DefaultProvider: isDef,
		},
		Password: body.Password,
	})
	if err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, 200, p)
}

func (s *Server) deleteEmailProvider(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	id, _ := pathInt64(r, "id")
	if err := s.Store.DeleteEmailProvider(r.Context(), u.ID, id); err != nil {
		storeErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) listEmailRecipients(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	items, err := s.Store.ListEmailRecipients(r.Context(), u.ID)
	if err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, 200, items)
}

func (s *Server) saveEmailRecipient(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	var body struct {
		ID               int64  `json:"id"`
		Name             string `json:"name"`
		Email            string `json:"email"`
		DefaultRecipient *bool  `json:"defaultRecipient"`
		IsDefault        bool   `json:"default"`
	}
	if err := readJSON(r, &body); err != nil || body.Email == "" {
		writeErr(w, 400, "email is required")
		return
	}
	if pathID, err := pathInt64(r, "id"); err == nil && pathID > 0 {
		body.ID = pathID
	}
	isDef := body.IsDefault
	if body.DefaultRecipient != nil {
		isDef = *body.DefaultRecipient
	}
	got, err := s.Store.SaveEmailRecipient(r.Context(), u.ID, model.EmailRecipient{
		ID:               body.ID,
		Name:             body.Name,
		Email:            body.Email,
		DefaultRecipient: isDef,
	})
	if err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, 200, got)
}

func (s *Server) deleteEmailRecipient(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	id, _ := pathInt64(r, "id")
	if err := s.Store.DeleteEmailRecipient(r.Context(), u.ID, id); err != nil {
		storeErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) sendBookEmail(w http.ResponseWriter, r *http.Request) {
	u, ok := requireUser(w, r)
	if !ok {
		return
	}
	if !u.Permissions.Admin && !u.Permissions.CanEmailBook {
		writeErr(w, 403, "Forbidden")
		return
	}
	var body struct {
		BookID       int64    `json:"bookId"`
		BookFileID   int64    `json:"bookFileId"`
		ProviderID   int64    `json:"providerId"`
		RecipientID  int64    `json:"recipientId"`
		RecipientIDs []int64  `json:"recipientIds"`
		Emails       []string `json:"emails"`
		Subject      string   `json:"subject"`
		Body         string   `json:"body"`
	}
	if err := readJSON(r, &body); err != nil {
		writeErr(w, 400, "Invalid request body")
		return
	}
	if body.BookID == 0 {
		if id, err := pathInt64(r, "bookId"); err == nil {
			body.BookID = id
		}
	}
	if body.BookID == 0 {
		writeErr(w, 400, "bookId is required")
		return
	}
	var prov *store.EmailProviderRow
	var err error
	if body.ProviderID != 0 {
		prov, err = s.Store.GetEmailProvider(r.Context(), u.ID, body.ProviderID)
	} else {
		prov, err = s.Store.DefaultEmailProvider(r.Context(), u.ID)
	}
	if err != nil {
		writeErr(w, 400, "No SMTP provider configured. Add one under email providers first.")
		return
	}
	recipientIDs := append([]int64{}, body.RecipientIDs...)
	if body.RecipientID > 0 {
		recipientIDs = append(recipientIDs, body.RecipientID)
	}
	var to []string
	to = append(to, body.Emails...)
	for _, rid := range recipientIDs {
		if rec, err := s.Store.GetEmailRecipient(r.Context(), u.ID, rid); err == nil {
			to = append(to, rec.Email)
		}
	}
	if len(to) == 0 {
		recs, _ := s.Store.ListEmailRecipients(r.Context(), u.ID)
		for _, rec := range recs {
			if rec.DefaultRecipient {
				to = append(to, rec.Email)
			}
		}
	}
	if len(to) == 0 {
		writeErr(w, 400, "No recipients")
		return
	}
	if _, ok := s.requireBookAccess(w, r, u, body.BookID); !ok {
		return
	}
	f, err := s.resolveBookFile(r.Context(), body.BookID, "", body.BookFileID)
	if err != nil {
		storeErr(w, err)
		return
	}
	b, _ := s.Store.GetBook(r.Context(), body.BookID, u.ID)
	subject := body.Subject
	if subject == "" && b != nil {
		subject = b.Title
	}
	err = mail.Send(mail.Provider{
		Host:        prov.Host,
		Port:        prov.Port,
		Username:    prov.Username,
		Password:    prov.Password,
		FromAddress: prov.FromAddress,
		Auth:        prov.Auth,
		STARTTLS:    prov.StartTLS,
	}, mail.Message{
		To:       to,
		Subject:  subject,
		Body:     body.Body,
		FilePath: f.FilePath,
		FileName: filepath.Base(f.FileName),
	})
	if err != nil {
		writeErr(w, 502, "SMTP send failed: "+err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
