package httpapi

import (
	"net/http"
	"path/filepath"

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
		ID          int64  `json:"id"`
		Name        string `json:"name"`
		Host        string `json:"host"`
		Port        int    `json:"port"`
		Username    string `json:"username"`
		Password    string `json:"password"`
		FromAddress string `json:"fromAddress"`
		AuthType    string `json:"authType"`
		StartTLS    *bool  `json:"starttls"`
		Shared      bool   `json:"shared"`
		IsDefault   bool   `json:"default"`
	}
	if err := readJSON(r, &body); err != nil || body.Host == "" || body.Name == "" {

		writeErr(w, 400, "name and host are required")
		return
	}
	if body.Port == 0 {
		body.Port = 587
	}
	start := true
	if body.StartTLS != nil {
		start = *body.StartTLS
	}
	p, err := s.Store.SaveEmailProvider(r.Context(), u.ID, store.EmailProviderRow{
		EmailProvider: model.EmailProvider{
			ID: body.ID, Name: body.Name, Host: body.Host, Port: body.Port,
			Username: body.Username, FromAddress: body.FromAddress, AuthType: body.AuthType,
			StartTLS: start, Shared: body.Shared, IsDefault: body.IsDefault,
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
	var body model.EmailRecipient
	if err := readJSON(r, &body); err != nil || body.Email == "" {
		writeErr(w, 400, "email is required")
		return
	}
	got, err := s.Store.SaveEmailRecipient(r.Context(), u.ID, body)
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
		ProviderID   int64    `json:"providerId"`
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
	var to []string
	to = append(to, body.Emails...)
	for _, rid := range body.RecipientIDs {
		if rec, err := s.Store.GetEmailRecipient(r.Context(), u.ID, rid); err == nil {
			to = append(to, rec.Email)
		}
	}
	if len(to) == 0 {
		recs, _ := s.Store.ListEmailRecipients(r.Context(), u.ID)
		for _, rec := range recs {
			if rec.IsDefault {
				to = append(to, rec.Email)
			}
		}
	}
	if len(to) == 0 {
		writeErr(w, 400, "No recipients")
		return
	}
	f, err := s.Store.GetPrimaryFile(r.Context(), body.BookID)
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
	writeJSON(w, 200, model.OKMsg("Email sent"))
}
