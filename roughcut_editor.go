package main

import (
	"context"
	"crypto/rand"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"io"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"time"

	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

//go:embed roughcutui/index.html
var roughCutHTML []byte

//go:embed roughcutui/editor.js
var roughCutJS []byte

type roughCutEditorData struct {
	SuggestKinds []string                 `json:"suggest_kinds,omitempty"`
	Ref          artifact.Ref             `json:"ref"`
	Plan         videoingest.RoughCutPlan `json:"plan"`
}

func roughCutEditorHandler(host, prefix string, data []byte, source *os.File, info os.FileInfo) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != host || (r.Method != http.MethodGet && r.Method != http.MethodHead) {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'unsafe-inline'; connect-src 'self'; media-src 'self'; base-uri 'none'; frame-ancestors 'none'; form-action 'none'")
		switch r.URL.Path {
		case prefix:
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write(roughCutHTML)
		case prefix + "editor.js":
			w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
			_, _ = w.Write(roughCutJS)
		case prefix + "plan.json":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write(data)
		case prefix + "video":
			w.Header().Set("Content-Type", "video/mp4")
			// SectionReader has a separate offset for concurrent Range requests.
			http.ServeContent(w, r, "source.mp4", info.ModTime(), io.NewSectionReader(source, 0, info.Size()))
		default:
			http.NotFound(w, r)
		}
	})
}

func runRoughCutEditor(args []string) error {
	fs := flag.NewFlagSet("roughcut-editor", flag.ContinueOnError)
	from := fs.String("from", "", "immutable plan reference")
	source := fs.String("source", "", "private local MP4")
	dir := fs.String("artifacts", "data/artifacts", "private artifact store")
	preferences := fs.String("preferences", "", "optional evaluated advisory preference reference")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if fs.NArg() != 0 || *from == "" || *source == "" || !strings.HasSuffix(strings.ToLower(*source), ".mp4") {
		return errors.New("roughcut-editor requires -from and a local MP4 -source")
	}
	ref, err := parseRecipeArtifactRef(*from)
	if err != nil || ref == nil {
		return errors.New("invalid plan reference")
	}
	store, err := artifact.NewFilesystem(*dir, maxArtifact)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	plan, err := artifact.ReadJSON[videoingest.RoughCutPlan](ctx, store, *ref, maxArtifact)
	if err != nil {
		return err
	}
	speech, err := artifact.ReadJSON[videoingest.Speech](ctx, store, plan.Transcript, maxArtifact)
	if err != nil {
		return err
	}
	tools := videoingest.FFmpegToolchain{}
	recomputed, err := videoingest.PlanRoughCut(ctx, *source, tools, speech, plan.Transcript, plan.Policy)
	if err != nil || !sameRecipeJSON(recomputed, plan) {
		return errors.New("plan differs from freshly measured source")
	}
	view := roughCutEditorData{Ref: *ref, Plan: plan}
	if *preferences != "" {
		pref, err := parseRecipeArtifactRef(*preferences)
		if err != nil || pref == nil {
			return errors.New("invalid preference evaluation reference")
		}
		view.SuggestKinds, err = loadEvaluatedCutPreferences(ctx, store, *pref, plan.Source.SHA256)
		if err != nil {
			return err
		}
	}
	data, err := json.Marshal(view)
	if err != nil {
		return err
	}
	file, err := os.Open(*source)
	if err != nil {
		return err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() != plan.Source.SizeBytes {
		return errors.New("invalid source file")
	}
	var token [24]byte
	if _, err := rand.Read(token[:]); err != nil {
		return err
	}
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return err
	}
	defer listener.Close()
	prefix := "/" + hex.EncodeToString(token[:]) + "/"
	host := listener.Addr().String()
	server := &http.Server{Handler: roughCutEditorHandler(host, prefix, data, file, info),
		ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 16 << 10}
	stop, done := signal.NotifyContext(context.Background(), os.Interrupt)
	defer done()
	go func() {
		<-stop.Done()
		_ = server.Close()
	}()
	fmt.Fprintln(os.Stderr, "Local review URL: http://"+host+prefix)
	fmt.Fprintln(os.Stderr, "Review is read-only; export decisions locally. Ctrl+C closes the server.")
	if err := server.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
