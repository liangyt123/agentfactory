package main

import (
	"context"
	"database/sql"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/liangyt123/agentfactory/internal/studioengine"
	"github.com/liangyt123/stepharbor"
	"github.com/liangyt123/stepharbor/plugins/codec/record"
	gormqueue "github.com/liangyt123/stepharbor/plugins/storage/gorm"
	"github.com/liangyt123/stepharbor/plugins/storage/sqlite"
	"github.com/liangyt123/stepharbor/src/recovery"
	"github.com/liangyt123/stepharbor/src/worker"
	"gorm.io/gorm"
	_ "modernc.org/sqlite"
)

//go:embed catalog.sql
var schema string

type studio struct {
	root      string
	db        *sql.DB
	app       *stepharbor.App
	jobs      *stepharbor.Handle[string, string]
	engine    studioengine.Engine
	uploading chan struct{}
	publish   sync.Mutex
}

var digestRE = regexp.MustCompile("^[a-f0-9]{64}$")
var idRE = regexp.MustCompile("^[a-f0-9]{32}$")
var selectionRE = regexp.MustCompile("^tmpl_[a-f0-9]{32}@[1-9][0-9]{0,15}$")

func privateSerialEngine(engine studioengine.Engine) bool {
	e, ok := engine.(interface{ PrivateSerial() bool })
	return ok && e.PrivateSerial()
}

func openStudio(ctx context.Context, root string, engine studioengine.Engine) (*studio, error) {
	root, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	if strings.ContainsAny(root, "?#") {
		return nil, errors.New("invalid storage directory")
	}
	if err = os.MkdirAll(root, 0700); err != nil {
		return nil, err
	}
	root, err = filepath.EvalSymlinks(root)
	if err != nil {
		return nil, err
	}
	if info, e := os.Stat(root); e != nil || !info.IsDir() || info.Mode().Perm()&0077 != 0 {
		return nil, errors.New("use a private storage directory (0700)")
	}
	dbPath := filepath.Join(root, "studio.sqlite")
	db, err := sql.Open("sqlite", dbPath+"?_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)&_pragma=journal_mode(WAL)&_txlock=immediate")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	s := &studio{root: root, db: db, engine: engine, uploading: make(chan struct{}, 2)}
	ok := false
	defer func() {
		if !ok {
			s.close()
		}
	}()
	if _, err = db.ExecContext(ctx, "BEGIN IMMEDIATE;"+schema+"COMMIT;"); err != nil {
		return nil, err
	}
	var version int
	if err = db.QueryRowContext(ctx, "SELECT max(version) FROM studio_schema").Scan(&version); err != nil || version != 1 {
		return nil, errors.New("incompatible studio catalog")
	}
	if err = s.cleanStaging(ctx); err != nil {
		return nil, err
	}
	s.app, err = stepharbor.Open(ctx, stepharbor.Config{
		Storage: sqlite.Storage(dbPath), RecordCodec: record.RecordOptions{}, Workers: 1,
		ConfigureWorker: func(_ stepharbor.WorkerInfo, c *worker.Config) error {
			c.Timeout = 2 * time.Hour
			c.Lease = time.Minute
			if privateSerialEngine(engine) {
				c.Recovery = recovery.Policy{MaxAttempts: 128, MaxDelay: 15 * time.Second,
					Delay: func(attempt int, err error) time.Duration {
						if studioengine.IsWaitingForLocalAssets(err) {
							return min(time.Duration(attempt)*time.Second, 15*time.Second)
						}
						if attempt < 3 {
							return time.Duration(attempt) * time.Second
						}
						return 0
					}}
			}
			return nil
		},
	})
	if err != nil {
		return nil, err
	}
	s.jobs, err = stepharbor.BindTask(s.app, "video-studio", "1", s.run)
	if err != nil {
		return nil, err
	}
	if err = s.app.Start(ctx); err != nil {
		return nil, err
	}
	ok = true
	return s, nil
}
func (s *studio) close() error {
	var err error
	if s.app != nil {
		err = s.app.Close()
	}
	return errors.Join(err, s.db.Close())
}
func (s *studio) space(owner string) string      { return filepath.Join(s.root, owner) }
func (s *studio) output(owner, id string) string { return filepath.Join(s.space(owner), "jobs", id) }
func (s *studio) source(owner, sha string) string {
	return filepath.Join(s.space(owner), "sources", sha+".mp4")
}

type submission struct {
	parent                                 string
	notes                                  int
	owner, id, key, title, kind, selection string
	media
}

var (
	errFull      = errors.New("workspace full")
	errReference = errors.New("reference cannot serve as original")
	errSelector  = errors.New("not an available template")
	errConflict  = errors.New("idempotency conflict")
)

func (s *studio) existing(ctx context.Context, q submission) (string, error) {
	var id, title, kind, sha, sel string
	err := s.db.QueryRowContext(ctx, "SELECT id,title,kind,source_sha,selection FROM studio_projects WHERE owner=? AND request_key=?", q.owner, q.key).Scan(&id, &title, &kind, &sha, &sel)
	if err != nil {
		return "", err
	}
	if q.title != title || q.kind != kind || q.sha != sha || q.kind == "render" && q.selection != sel {
		return "", errConflict
	}
	return id, nil
}
func (s *studio) submit(ctx context.Context, q submission) (string, error) {
	if id, err := s.existing(ctx, q); !errors.Is(err, sql.ErrNoRows) {
		return id, err
	}
	now := time.Now().UnixMilli()
	err := s.jobs.Submit(ctx, q.id, q.id, gormqueue.Write(func(tx *gorm.DB) error {
		var active int
		if e := tx.Raw("SELECT count(*) FROM studio_jobs j JOIN studio_projects p ON p.id=j.project_id WHERE p.owner=? AND j.status IN ('queued','running')", q.owner).Row().Scan(&active); e != nil {
			return e
		}
		if active >= 3 {
			return errFull
		}
		if q.kind == "render" && q.selection != "manual" {
			var reference string
			e := tx.Raw("SELECT p.source_sha FROM studio_versions v JOIN studio_projects p ON v.project_id=p.id AND v.owner=p.owner WHERE v.owner=? AND v.selection=?", q.owner, q.selection).Row().Scan(&reference)
			if errors.Is(e, sql.ErrNoRows) {
				return errSelector
			}
			if e != nil {
				return e
			}
			if reference == q.sha {
				return errReference
			}
		}
		if e := tx.Exec("INSERT OR IGNORE INTO studio_media VALUES(?,?,?,?,?,?)", q.owner, q.sha, q.size, q.width, q.height, q.duration).Error; e != nil {
			return e
		}
		var used, total int64
		if e := tx.Raw("SELECT sum(CASE WHEN owner=? THEN bytes ELSE 0 END),sum(bytes) FROM studio_media", q.owner).Row().Scan(&used, &total); e != nil {
			return e
		}
		if used > 4<<30 || total > 16<<30 {
			return errFull
		}
		if e := tx.Exec("INSERT INTO studio_projects VALUES(?,?,?,?,?,?,?,?)", q.id, q.owner, q.title, q.kind, q.sha, q.selection, q.key, now).Error; e != nil {
			return e
		}
		if q.parent != "" {
			res := tx.Exec("UPDATE studio_reviews SET verdict='returned',revision=?,decided=? WHERE project_id=? AND verdict='pending' AND (SELECT count(*) FROM studio_notes WHERE project_id=?)=?", q.id, now, q.parent, q.parent, q.notes)
			if res.Error != nil || res.RowsAffected != 1 {
				return errConflict
			}
		}
		if q.selection == "manual" {
			if e := tx.Exec("INSERT INTO studio_reviews(project_id,digest,duration) VALUES(?,?,?)", q.id, q.sha, q.duration).Error; e != nil {
				return e
			}
			return tx.Exec("INSERT INTO studio_jobs(project_id,status,stage,updated) VALUES(?,'blocked','human_review',?)", q.id, now).Error
		}
		return tx.Exec("INSERT INTO studio_jobs(project_id,status,stage,updated) VALUES(?,'queued','queued',?)", q.id, now).Error
	}))
	if err != nil {
		// A second submission or an ambiguous response may already have committed.
		if id, e := s.existing(ctx, q); e == nil || errors.Is(e, errConflict) {
			return id, e
		}
		return "", err
	}
	return q.id, nil
}

// The work item contains only an opaque ID. No source path, provider flags,
// acceptance token or template digest comes from the browser.
func (s *studio) run(ctx context.Context, id string) (string, error) {
	if !idRE.MatchString(id) {
		return "", errors.New("invalid work item")
	}
	var owner, status string
	var created int64
	var req studioengine.Request
	err := s.db.QueryRowContext(ctx, `SELECT p.owner,j.status,p.kind,p.selection,p.source_sha,p.created,
 COALESCE(v.rule_sha,''),COALESCE(v.skill_sha,'')
 FROM studio_projects p JOIN studio_jobs j ON j.project_id=p.id
 LEFT JOIN studio_versions v ON p.kind='render' AND v.owner=p.owner AND v.selection=p.selection
 WHERE p.id=?`, id).Scan(&owner, &status, &req.Kind, &req.Selection, &req.SourceSHA256, &created, &req.RuleSHA256, &req.SkillSHA256)
	if err != nil {
		return "", err
	}
	serial := req.Kind == "render" && privateSerialEngine(s.engine)
	switch status {
	case "queued":
	case "running":
		if !serial {
			return s.stop(id, "blocked", "interrupted")
		}
		// The worker has reclaimed this same order. The serial engine
		// alone may use verified, non-overwriting recovery checkpoints.
	default:
		return status, nil
	}
	change, err := s.db.ExecContext(ctx, "UPDATE studio_jobs SET status='running',stage='inspect',reason='',updated=? WHERE project_id=? AND status=?", time.Now().UnixMilli(), id, status)
	if err != nil {
		return "", err
	}
	if n, _ := change.RowsAffected(); n != 1 {
		return "", errors.New("work already claimed")
	}
	if !digestRE.MatchString(owner) || !digestRE.MatchString(req.SourceSHA256) || !selectionRE.MatchString(req.Selection) {
		return s.stop(id, "failed", "invalid_job")
	}
	req.Workspace = s.space(owner)
	req.SourcePath = s.source(owner, req.SourceSHA256)
	req.OutputDir = s.output(owner, id)
	if req.Kind == "render" && (!digestRE.MatchString(req.RuleSHA256) || !digestRE.MatchString(req.SkillSHA256)) {
		return s.stop(id, "blocked", "template_unavailable")
	}
	if err := s.db.QueryRowContext(ctx, `SELECT json_group_array(json_object('ms',ms,'end_ms',end_ms,'category',category,'note',note)) FROM studio_notes n JOIN studio_reviews a USING(project_id) WHERE a.revision=?`, id).Scan(&req.HumanNotes); err != nil {
		return s.stop(id, "blocked", "storage_unavailable")
	}
	result, err := s.engine.Run(ctx, req, func(stage string) error {
		switch stage {
		case "inspect", "analyze", "verify_template", "transcribe", "direct", "design", "assets", "render", "verify":
		default:
			return fmt.Errorf("unknown studio stage")
		}
		res, e := s.db.ExecContext(ctx, "UPDATE studio_jobs SET stage=?,updated=? WHERE project_id=? AND status='running'", stage, time.Now().UnixMilli(), id)
		if e != nil {
			return e
		}
		if n, _ := res.RowsAffected(); n != 1 {
			return errors.New("work no longer active")
		}
		return nil
	})
	if ctx.Err() != nil {
		if serial {
			return "", ctx.Err()
		}
		return s.stop(id, "blocked", "interrupted")
	}
	if err != nil {
		if serial && studioengine.IsWaitingForLocalAssets(err) {
			if time.Since(time.UnixMilli(created)) >= 30*time.Minute {
				return s.stop(id, "blocked", "waiting_assets_budget_exhausted")
			}
			changed, updateErr := s.db.ExecContext(ctx, "UPDATE studio_jobs SET status='queued',stage='assets',reason='waiting_assets',updated=? WHERE project_id=? AND status='running'", time.Now().UnixMilli(), id)
			if updateErr != nil {
				return "", updateErr
			}
			if n, _ := changed.RowsAffected(); n != 1 {
				return "", recovery.Permanent(errors.New("work no longer active"))
			}
			return "", err // existing worker releases the slot and retries the same ID
		}
		var b *studioengine.Blocked
		if errors.As(err, &b) {
			return s.stop(id, "blocked", b.Code)
		}
		return s.stop(id, "failed", "workflow_failed")
	}
	if !digestRE.MatchString(result.RuleSHA256) || !digestRE.MatchString(result.SkillSHA256) {
		return s.stop(id, "blocked", "template_unavailable")
	}
	var bytes int64
	var filmDuration int64
	var summaryJSON []byte
	target := "ready"
	if req.Kind == "learn" {
		if result.TemplateSummary == nil || result.TemplateSummary.Validate() != nil {
			return s.stop(id, "blocked", "template_summary_unavailable")
		}
		summaryJSON, err = json.Marshal(result.TemplateSummary)
		if err != nil || len(summaryJSON) > maxTemplateSummary {
			return s.stop(id, "blocked", "template_summary_unavailable")
		}
	}
	if req.Kind == "render" {
		var unchanged bool
		if err := s.db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM studio_reviews WHERE revision=? AND digest=?)", id, result.FinalSHA256).Scan(&unchanged); err != nil || unchanged {
			return s.stop(id, "blocked", "unchanged_revision")
		}
		if result.RuleSHA256 != req.RuleSHA256 || result.SkillSHA256 != req.SkillSHA256 {
			return s.stop(id, "blocked", "template_changed")
		}
		if !studioengine.VerifyPublishedPlayback(ctx, s.space(owner), result.Playback, result.FinalSHA256, req.Selection, req.RuleSHA256) {
			return s.stop(id, "blocked", "quality_not_accepted")
		}
		file, n, e := s.film(ctx, owner, id, result.FinalSHA256)
		if e != nil {
			return s.stop(id, "blocked", "quality_not_accepted")
		}
		file.Close()
		info, err := probe(ctx, file.Name())
		if err != nil {
			return s.stop(id, "blocked", "quality_not_accepted")
		}
		filmDuration = info.duration
		bytes = n
		target = "completed"
	}
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		return "", e
	}
	defer tx.Rollback()
	now := time.Now().UnixMilli()
	res, e := tx.ExecContext(ctx, "UPDATE studio_jobs SET status=?,stage='done',updated=? WHERE project_id=? AND status='running'", target, now, id)
	if e != nil {
		return "", e
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return "", errors.New("stale job")
	}
	if target == "ready" {
		_, e = tx.ExecContext(ctx, "INSERT INTO studio_versions(owner,selection,project_id,rule_sha,skill_sha) VALUES(?,?,?,?,?)", owner, req.Selection, id, result.RuleSHA256, result.SkillSHA256)
		if e == nil {
			_, e = tx.ExecContext(ctx, "INSERT INTO studio_template_summaries(owner,selection,rule_sha,skill_sha,payload) VALUES(?,?,?,?,?)",
				owner, req.Selection, result.RuleSHA256, result.SkillSHA256, string(summaryJSON))
		}
	} else {
		_, e = tx.ExecContext(ctx, "INSERT INTO studio_deliveries VALUES(?,?,?,?)", id, result.FinalSHA256, bytes, now)
		if e == nil {
			_, e = tx.ExecContext(ctx, "INSERT INTO studio_reviews(project_id,digest,duration) VALUES(?,?,?)", id, result.FinalSHA256, filmDuration)
		}
		if e == nil {
			_, e = tx.ExecContext(ctx, "INSERT INTO studio_playback_approvals VALUES(?,?,?)", id, result.Playback.SHA256, result.Playback.Size)
		}
	}
	if e != nil {
		return "", e
	}
	return target, tx.Commit()
}
func (s *studio) stop(id, status, reason string) (string, error) {
	_, err := s.db.Exec("UPDATE studio_jobs SET status=?,reason=?,updated=? WHERE project_id=? AND status='running'", status, reason, time.Now().UnixMilli(), id)
	return status, err
}
