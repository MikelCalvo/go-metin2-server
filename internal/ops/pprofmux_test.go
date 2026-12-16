package ops

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	dbmigrations "github.com/MikelCalvo/go-metin2-server/db/migrations"
	"github.com/MikelCalvo/go-metin2-server/internal/accountstore"
	"github.com/MikelCalvo/go-metin2-server/internal/buildinfo"
	"github.com/MikelCalvo/go-metin2-server/internal/interactionstore"
	"github.com/MikelCalvo/go-metin2-server/internal/itemstore"
	"github.com/MikelCalvo/go-metin2-server/internal/loginticket"
	"github.com/MikelCalvo/go-metin2-server/internal/queststate"
	"github.com/MikelCalvo/go-metin2-server/internal/staticstore"
	"github.com/MikelCalvo/go-metin2-server/internal/worldruntime"
)

const (
	expectedBootstrapMigrationStatusSHA256                     = "76ab086217590515cb9b1eb72d78f49abf766da977998c4c60b41825c8e92f78"
	expectedBootstrapMigrationDownSHA256                       = "140e8ba3c7a1c89cd942c13ef40160c74df5619093fe8c287c69cb978dba822d"
	expectedAccountCharacterRosterStatusSHA256                 = "5385c65b2f00b6c64567d604176f99f84b39afae62d840939e49ab2994b053af"
	expectedAccountCharacterRosterDownSHA256                   = "cd8877ab1e88c4fe9a55d350bd5a89e1961ac88bd01423c5c1a1b0b8af37dc94"
	expectedCharacterItemStateStatusSHA256                     = "122e94f3d39975a6d1cf7e2d9321177a408e195be484e5ea2ffd5a8fa61c9a24"
	expectedCharacterQuestStateStatusSHA256                    = "d67b53bc4f6aeaf74e9721f760ab05279037293f4de9e7b0079813984de56862"
	expectedItemTemplateStateStatusSHA256                      = "6b615d308f7a0b3a0c8a67ebd16661a3fe7d7c5e608ee397127398f4e6fa2e4c"
	expectedItemTemplateSafeboxRejectStatusSHA256              = "83b5af7214706ffe8884d1ec841a190c2f6bf220b3899f11aa3850340643c280"
	expectedAuthLoginTicketHandoffStatusSHA256                 = "e42ae108f6b12938f4f622cc6c71f1d091ad5fc51c9892df78c6f05f3207eae9"
	expectedStaticActorContentStateStatusSHA256                = "303d4608766de8147c676e4d93f27e53a3744bf09343b060ec662d9c2378d9ad"
	expectedItemTemplateRefineInfoStatusSHA256                 = "89ff5fd8c8e7f4c97a580b59d5b80196d5200aa0f19e1a3281691104e906788d"
	expectedBootstrapGroundItemStateStatusSHA256               = "7c7c3b9e20c680224777955be2d15dd86326d511208fa17e4048ec41beaf4abb"
	expectedCharacterPointStateStatusSHA256                    = "2034ab84227eaa0701a257ed1dbd592d18e4d33fa09add30e05e93dcf4c8dc43"
	expectedStaticActorPVEInteractionStatusSHA256              = "97570fea21e09c8c744601d433ddf0bde0f302e61eb0a9d72c5c55a7d8f5bf60"
	expectedStaticActorCombatProfileStatusSHA256               = "1ec2fff925f5d67303be45c770e52379a42339ee9d545ec80dd65ff0ddde319e"
	expectedCharacterSafeboxStateStatusSHA256                  = "d800cec5d07278a6fa0b9d9004a0de3542e57c19b8565336fdbd865a6458caa4"
	expectedCharacterSafeboxMoneyStatusSHA256                  = "b34a824a3633704b6292bc76ac031e0ef55ebe5bd95a8f13f5a495f42fdc83df"
	expectedStaticActorCombatProfileChaseDelayStatusSHA256     = "46a250eb43cf8c028e8e3c3c51796b5a7a4ad0bc1a48c842eaf6b497dc500f26"
	expectedStaticActorCombatProfileReturnDelayStatusSHA256    = "8bd010e58d13ddbe1648d3ba5856f9ab8928b7884d016700fb7c1319d98099e0"
	expectedStaticActorCombatProfileHomewardDelayStatusSHA256  = "406280f0b2015794eedb71b996af0ea3c46fc7c175d90c5c0b2e35b5d318e7eb"
	expectedStaticActorCombatProfileMaxStepStatusSHA256        = "3ca62a66d7e7fceadb6cc0026d789351e2964a5e3e12994440afe15368f70126"
	expectedStaticActorCombatProfileReactionDelayStatusSHA256  = "406145d66bdeaf91828ffde4dda055eee4cb646cd49e6d2f335e6828af902701"
	expectedItemTemplateRefineKeepOnFailStatusSHA256           = "d30200655fde0196ed58133a10731313b3e78f95075bc96f10195f1543270ec0"
	expectedItemTemplateRefineFailResultVnumStatusSHA256       = "49d20bbbe9c1e8649d4adcfb67e44486c227f252884461140b8c74cda013cc67"
	expectedCharacterMyShopUnitPricesStatusSHA256              = "2601e7d972f4e65fb824680d291916cd6a91f5f0cea798211934c22f64ff632f"
	expectedCharacterItemInstanceSocketsStatusSHA256           = "77b20a6cf165b6a8ad3c4da9f57bfd62ad1138c9138f395212d35aa361863dd0"
	expectedCharacterSafeboxItemInstanceSocketsStatusSHA256    = "b8147582356c6adba99a3ddd7beb532494168026362b1309286f89da6f6f4394"
	expectedBootstrapGroundItemInstanceSocketsStatusSHA256     = "56a3c4641d50a9ff9ccfa093d9724be26578975a698e1394ec9d52c5614e3057"
	expectedCharacterItemInstanceAttributesStatusSHA256        = "79290176e5331cf33c968aafc7cafcb62323b24b882c9425237777b96d733085"
	expectedCharacterSafeboxItemInstanceAttributesStatusSHA256 = "315aaf590009a3548a4bc4a2f46a0a9f76d70bf768ba8c6f2c7d43c4e8f1b36c"
	expectedBootstrapGroundItemInstanceAttributesStatusSHA256  = "c7afca9b9e68e99926b644298df476dfb1bed88667246d0783d8b0a6f8c9df31"
)

func TestHealthzEndpointIncludesServiceName(t *testing.T) {
	mux := NewPprofMux("gamed")

	req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, rec.Code)
	}

	if !strings.Contains(rec.Body.String(), "gamed ok") {
		t.Fatalf("unexpected health body %q", rec.Body.String())
	}
}

func TestLocalBuildInfoEndpointReturnsJSONSnapshotForLoopbackGet(t *testing.T) {
	originalVersion := buildinfo.Version
	originalCommit := buildinfo.Commit
	originalBuildDate := buildinfo.BuildDate
	t.Cleanup(func() {
		buildinfo.Version = originalVersion
		buildinfo.Commit = originalCommit
		buildinfo.BuildDate = originalBuildDate
	})

	buildinfo.Version = "v0.1.0-test"
	buildinfo.Commit = "abc1234"
	buildinfo.BuildDate = "2026-08-19T12:00:00Z"

	mux := NewPprofMux("gamed")
	req := httptest.NewRequest(http.MethodGet, "/local/build-info", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, rec.Code)
	}
	if contentType := rec.Header().Get("Content-Type"); !strings.Contains(contentType, "application/json") {
		t.Fatalf("expected application/json content type, got %q", contentType)
	}
	body, err := io.ReadAll(rec.Body)
	if err != nil {
		t.Fatalf("read response body: %v", err)
	}
	for _, want := range []string{`"version":"v0.1.0-test"`, `"commit":"abc1234"`, `"build_date":"2026-08-19T12:00:00Z"`} {
		if !strings.Contains(string(body), want) {
			t.Fatalf("expected %s in body %q", want, string(body))
		}
	}
}

func TestLocalBuildInfoEndpointRejectsNonLoopbackRemoteAddr(t *testing.T) {
	mux := NewPprofMux("authd")
	req := httptest.NewRequest(http.MethodGet, "/local/build-info", nil)
	req.RemoteAddr = "198.51.100.10:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected status %d, got %d", http.StatusForbidden, rec.Code)
	}
}

func TestLocalBuildInfoEndpointRejectsWrongMethod(t *testing.T) {
	mux := NewPprofMux("gamed")
	req := httptest.NewRequest(http.MethodPost, "/local/build-info", strings.NewReader("ignored"))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected status %d, got %d", http.StatusMethodNotAllowed, rec.Code)
	}
}

func TestPprofIndexIsReachable(t *testing.T) {
	mux := NewPprofMux("gamed")

	req := httptest.NewRequest(http.MethodGet, "/debug/pprof/", nil)
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, rec.Code)
	}

	if !strings.Contains(rec.Body.String(), "profile") {
		t.Fatalf("expected pprof index page, got %q", rec.Body.String())
	}
}

func TestLocalAccountStoreValidateEndpointReturnsSummaryForLoopbackPost(t *testing.T) {
	validator := &stubAccountStoreValidator{summary: map[string]any{"account_count": 2, "character_count": 3, "logins": []string{"alpha", "zeta"}, "crash_temp_count": 1, "crash_temp_files": []string{".account-crashed.json"}}}
	mux := RegisterLocalAccountStoreValidateEndpoint(NewPprofMux("gamed"), validator.Validate)

	req := httptest.NewRequest(http.MethodPost, "/local/account-store/validate", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, rec.Code)
	}
	if validator.calls != 1 {
		t.Fatalf("expected validator to be called once, got %d", validator.calls)
	}
	body := rec.Body.String()
	for _, want := range []string{`"account_count":2`, `"character_count":3`, `"logins":["alpha","zeta"]`, `"crash_temp_count":1`, `"crash_temp_files":[".account-crashed.json"]`} {
		if !strings.Contains(body, want) {
			t.Fatalf("expected response body to contain %s, got %s", want, body)
		}
	}
	if got := rec.Header().Get("Content-Type"); !strings.HasPrefix(got, "application/json") {
		t.Fatalf("expected JSON content type, got %q", got)
	}
}

func TestLocalAccountStoreValidateEndpointRejectsNonLoopbackRemoteAddr(t *testing.T) {
	validator := &stubAccountStoreValidator{summary: map[string]any{"account_count": 1}}
	mux := RegisterLocalAccountStoreValidateEndpoint(NewPprofMux("gamed"), validator.Validate)

	req := httptest.NewRequest(http.MethodPost, "/local/account-store/validate", nil)
	req.RemoteAddr = "203.0.113.10:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected status %d, got %d", http.StatusForbidden, rec.Code)
	}
	if validator.calls != 0 {
		t.Fatalf("expected validator not to be called, got %d", validator.calls)
	}
}

func TestLocalAccountStoreValidateEndpointRejectsWrongMethod(t *testing.T) {
	validator := &stubAccountStoreValidator{summary: map[string]any{"account_count": 1}}
	mux := RegisterLocalAccountStoreValidateEndpoint(NewPprofMux("gamed"), validator.Validate)

	req := httptest.NewRequest(http.MethodGet, "/local/account-store/validate", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected status %d, got %d", http.StatusMethodNotAllowed, rec.Code)
	}
	if validator.calls != 0 {
		t.Fatalf("expected validator not to be called, got %d", validator.calls)
	}
}

func TestLocalAccountStoreValidateEndpointRejectsUnexpectedBody(t *testing.T) {
	validator := &stubAccountStoreValidator{summary: map[string]any{"account_count": 1}}
	mux := RegisterLocalAccountStoreValidateEndpoint(NewPprofMux("gamed"), validator.Validate)

	req := httptest.NewRequest(http.MethodPost, "/local/account-store/validate", strings.NewReader(`{"confirm":true}`))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected status %d, got %d", http.StatusBadRequest, rec.Code)
	}
	if validator.calls != 0 {
		t.Fatalf("expected validator not to be called, got %d", validator.calls)
	}
}

func TestLocalAccountStoreValidateEndpointRejectsOversizedBody(t *testing.T) {
	validator := &stubAccountStoreValidator{summary: map[string]any{"account_count": 1}}
	mux := RegisterLocalAccountStoreValidateEndpoint(NewPprofMux("gamed"), validator.Validate)

	req := httptest.NewRequest(http.MethodPost, "/local/account-store/validate", strings.NewReader(strings.Repeat(" ", maxLocalAccountStoreMutationBodyBytes+1)))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("expected status %d, got %d", http.StatusRequestEntityTooLarge, rec.Code)
	}
	if validator.calls != 0 {
		t.Fatalf("expected validator not to be called, got %d", validator.calls)
	}
}

func TestLocalAccountStoreValidateEndpointReportsValidationFailure(t *testing.T) {
	validator := &stubAccountStoreValidator{err: errStubAccountStoreInvalid}
	mux := RegisterLocalAccountStoreValidateEndpoint(NewPprofMux("gamed"), validator.Validate)

	req := httptest.NewRequest(http.MethodPost, "/local/account-store/validate", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusConflict {
		t.Fatalf("expected status %d, got %d", http.StatusConflict, rec.Code)
	}
	if validator.calls != 1 {
		t.Fatalf("expected validator to be called once, got %d", validator.calls)
	}
}

func TestLocalAccountStoreCrashTempCleanupEndpointReturnsSummaryForLoopbackPost(t *testing.T) {
	cleaner := &stubAccountStoreCrashTempCleaner{summary: map[string]any{"account_count": 2, "character_count": 3, "logins": []string{"alpha", "zeta"}}}
	mux := RegisterLocalAccountStoreCrashTempCleanupEndpoint(NewPprofMux("gamed"), cleaner.Cleanup)

	req := httptest.NewRequest(http.MethodPost, "/local/account-store/crash-temps/cleanup", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, rec.Code)
	}
	if cleaner.calls != 1 {
		t.Fatalf("expected cleaner to be called once, got %d", cleaner.calls)
	}
	body := rec.Body.String()
	for _, want := range []string{`"account_count":2`, `"character_count":3`, `"logins":["alpha","zeta"]`} {
		if !strings.Contains(body, want) {
			t.Fatalf("expected response body to contain %s, got %s", want, body)
		}
	}
	if got := rec.Header().Get("Content-Type"); !strings.HasPrefix(got, "application/json") {
		t.Fatalf("expected JSON content type, got %q", got)
	}
}

func TestLocalAccountStoreCrashTempCleanupEndpointRejectsNonLoopbackRemoteAddr(t *testing.T) {
	cleaner := &stubAccountStoreCrashTempCleaner{summary: map[string]any{"account_count": 1}}
	mux := RegisterLocalAccountStoreCrashTempCleanupEndpoint(NewPprofMux("gamed"), cleaner.Cleanup)

	req := httptest.NewRequest(http.MethodPost, "/local/account-store/crash-temps/cleanup", nil)
	req.RemoteAddr = "203.0.113.10:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected status %d, got %d", http.StatusForbidden, rec.Code)
	}
	if cleaner.calls != 0 {
		t.Fatalf("expected cleaner not to be called, got %d", cleaner.calls)
	}
}

func TestLocalAccountStoreCrashTempCleanupEndpointRejectsWrongMethod(t *testing.T) {
	cleaner := &stubAccountStoreCrashTempCleaner{summary: map[string]any{"account_count": 1}}
	mux := RegisterLocalAccountStoreCrashTempCleanupEndpoint(NewPprofMux("gamed"), cleaner.Cleanup)

	req := httptest.NewRequest(http.MethodGet, "/local/account-store/crash-temps/cleanup", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected status %d, got %d", http.StatusMethodNotAllowed, rec.Code)
	}
	if cleaner.calls != 0 {
		t.Fatalf("expected cleaner not to be called, got %d", cleaner.calls)
	}
}

func TestLocalAccountStoreCrashTempCleanupEndpointRejectsUnexpectedBody(t *testing.T) {
	cleaner := &stubAccountStoreCrashTempCleaner{summary: map[string]any{"account_count": 1}}
	mux := RegisterLocalAccountStoreCrashTempCleanupEndpoint(NewPprofMux("gamed"), cleaner.Cleanup)

	req := httptest.NewRequest(http.MethodPost, "/local/account-store/crash-temps/cleanup", strings.NewReader(`{"confirm":true}`))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected status %d, got %d", http.StatusBadRequest, rec.Code)
	}
	if cleaner.calls != 0 {
		t.Fatalf("expected cleaner not to be called, got %d", cleaner.calls)
	}
}

func TestLocalAccountStoreCrashTempCleanupEndpointRejectsOversizedBody(t *testing.T) {
	cleaner := &stubAccountStoreCrashTempCleaner{summary: map[string]any{"account_count": 1}}
	mux := RegisterLocalAccountStoreCrashTempCleanupEndpoint(NewPprofMux("gamed"), cleaner.Cleanup)

	req := httptest.NewRequest(http.MethodPost, "/local/account-store/crash-temps/cleanup", strings.NewReader(strings.Repeat(" ", maxLocalAccountStoreMutationBodyBytes+1)))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("expected status %d, got %d", http.StatusRequestEntityTooLarge, rec.Code)
	}
	if cleaner.calls != 0 {
		t.Fatalf("expected cleaner not to be called, got %d", cleaner.calls)
	}
}

func TestLocalAccountStoreCrashTempCleanupEndpointReportsCleanupFailure(t *testing.T) {
	cleaner := &stubAccountStoreCrashTempCleaner{err: errStubAccountStoreInvalid}
	mux := RegisterLocalAccountStoreCrashTempCleanupEndpoint(NewPprofMux("gamed"), cleaner.Cleanup)

	req := httptest.NewRequest(http.MethodPost, "/local/account-store/crash-temps/cleanup", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusConflict {
		t.Fatalf("expected status %d, got %d", http.StatusConflict, rec.Code)
	}
	if cleaner.calls != 1 {
		t.Fatalf("expected cleaner to be called once, got %d", cleaner.calls)
	}
}

func TestLocalAccountStoreBackupEndpointBacksUpToLoopbackRequestedDirectory(t *testing.T) {
	backer := &stubAccountStoreBacker{summary: map[string]any{"account_count": 2, "character_count": 3, "logins": []string{"alpha", "zeta"}}}
	mux := RegisterLocalAccountStoreBackupEndpoint(NewPprofMux("gamed"), backer.Backup)

	req := httptest.NewRequest(http.MethodPost, "/local/account-store/backup", strings.NewReader(`{"dst_dir":"/tmp/account-backup"}`))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, rec.Code)
	}
	if backer.calls != 1 || backer.dstDir != "/tmp/account-backup" {
		t.Fatalf("expected backup callback once with requested dst dir, calls=%d dst=%q", backer.calls, backer.dstDir)
	}
	body := rec.Body.String()
	for _, want := range []string{`"account_count":2`, `"character_count":3`, `"logins":["alpha","zeta"]`} {
		if !strings.Contains(body, want) {
			t.Fatalf("expected response body to contain %s, got %s", want, body)
		}
	}
	if got := rec.Header().Get("Content-Type"); !strings.HasPrefix(got, "application/json") {
		t.Fatalf("expected JSON content type, got %q", got)
	}
}

func TestLocalAccountStoreBackupEndpointRejectsNonLoopbackRemoteAddr(t *testing.T) {
	backer := &stubAccountStoreBacker{summary: map[string]any{"account_count": 1}}
	mux := RegisterLocalAccountStoreBackupEndpoint(NewPprofMux("gamed"), backer.Backup)

	req := httptest.NewRequest(http.MethodPost, "/local/account-store/backup", strings.NewReader(`{"dst_dir":"/tmp/account-backup"}`))
	req.RemoteAddr = "203.0.113.10:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected status %d, got %d", http.StatusForbidden, rec.Code)
	}
	if backer.calls != 0 {
		t.Fatalf("expected backup callback not to be called, got %d", backer.calls)
	}
}

func TestLocalAccountStoreBackupEndpointRejectsInvalidBody(t *testing.T) {
	backer := &stubAccountStoreBacker{summary: map[string]any{"account_count": 1}}
	mux := RegisterLocalAccountStoreBackupEndpoint(NewPprofMux("gamed"), backer.Backup)

	for _, body := range []string{``, `{"dst_dir":"   "}`, `{"dst_dir":"/tmp/account-backup","extra":true}`, `{"dst_dir":"/tmp/account-backup"} {}`} {
		t.Run(body, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/local/account-store/backup", strings.NewReader(body))
			req.RemoteAddr = "127.0.0.1:12345"
			rec := httptest.NewRecorder()

			mux.ServeHTTP(rec, req)

			if rec.Code != http.StatusBadRequest {
				t.Fatalf("expected status %d, got %d", http.StatusBadRequest, rec.Code)
			}
		})
	}
	if backer.calls != 0 {
		t.Fatalf("expected backup callback not to be called, got %d", backer.calls)
	}
}

func TestLocalAccountStoreBackupEndpointRejectsOversizedBody(t *testing.T) {
	backer := &stubAccountStoreBacker{summary: map[string]any{"account_count": 1}}
	mux := RegisterLocalAccountStoreBackupEndpoint(NewPprofMux("gamed"), backer.Backup)
	body := `{"dst_dir":"` + strings.Repeat("a", 4097) + `"}`

	req := httptest.NewRequest(http.MethodPost, "/local/account-store/backup", strings.NewReader(body))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("expected status %d, got %d", http.StatusRequestEntityTooLarge, rec.Code)
	}
	if backer.calls != 0 {
		t.Fatalf("expected backup callback not to be called, got %d", backer.calls)
	}
}

func TestLocalAccountStoreBackupEndpointRejectsInvalidUTF8Body(t *testing.T) {
	backer := &stubAccountStoreBacker{summary: map[string]any{"account_count": 1}}
	mux := RegisterLocalAccountStoreBackupEndpoint(NewPprofMux("gamed"), backer.Backup)
	body := append([]byte(`{"dst_dir":"/tmp/account-`), 0xff)
	body = append(body, []byte(`-backup"}`)...)

	req := httptest.NewRequest(http.MethodPost, "/local/account-store/backup", bytes.NewReader(body))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected status %d, got %d", http.StatusBadRequest, rec.Code)
	}
	if backer.calls != 0 {
		t.Fatalf("expected backup callback not to be called, got %d", backer.calls)
	}
}

func TestDecodeStrictLocalAccountStoreMutationRequestRejectsInvalidUTF8(t *testing.T) {
	raw := append([]byte(`{"dst_dir":"/tmp/account-`), 0xff)
	raw = append(raw, []byte(`-backup"}`)...)

	var request localAccountStoreBackupRequest
	if decodeStrictLocalAccountStoreMutationRequest(raw, &request) {
		t.Fatalf("expected invalid UTF-8 mutation request body to be rejected, got %+v", request)
	}
}

func TestLocalAccountStoreBackupEndpointReportsBackupFailure(t *testing.T) {
	backer := &stubAccountStoreBacker{err: errStubAccountStoreInvalid}
	mux := RegisterLocalAccountStoreBackupEndpoint(NewPprofMux("gamed"), backer.Backup)

	req := httptest.NewRequest(http.MethodPost, "/local/account-store/backup", strings.NewReader(`{"dst_dir":"/tmp/account-backup"}`))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusConflict {
		t.Fatalf("expected status %d, got %d", http.StatusConflict, rec.Code)
	}
	if backer.calls != 1 {
		t.Fatalf("expected backup callback to be called once, got %d", backer.calls)
	}
}

func TestLocalAccountStoreBackupEndpointRejectsWrongMethod(t *testing.T) {
	backer := &stubAccountStoreBacker{summary: map[string]any{"account_count": 1}}
	mux := RegisterLocalAccountStoreBackupEndpoint(NewPprofMux("gamed"), backer.Backup)

	req := httptest.NewRequest(http.MethodGet, "/local/account-store/backup", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected status %d, got %d", http.StatusMethodNotAllowed, rec.Code)
	}
	if backer.calls != 0 {
		t.Fatalf("expected backup callback not to be called, got %d", backer.calls)
	}
}

func TestLocalAccountStoreBackupValidateEndpointDryRunsLoopbackRequestedSource(t *testing.T) {
	validator := &stubAccountStoreBackupValidator{summary: map[string]any{"account_count": 2, "character_count": 3, "logins": []string{"alpha", "zeta"}, "crash_temp_count": 1, "crash_temp_files": []string{".account-crashed.json"}}}
	mux := RegisterLocalAccountStoreBackupValidateEndpoint(NewPprofMux("gamed"), validator.ValidateBackup)

	req := httptest.NewRequest(http.MethodPost, "/local/account-store/backup/validate", strings.NewReader(`{"src_dir":"/tmp/account-backup"}`))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, rec.Code)
	}
	if validator.calls != 1 || validator.srcDir != "/tmp/account-backup" {
		t.Fatalf("expected validate callback once with requested src dir, calls=%d src=%q", validator.calls, validator.srcDir)
	}
	body := rec.Body.String()
	for _, want := range []string{`"account_count":2`, `"character_count":3`, `"logins":["alpha","zeta"]`, `"crash_temp_count":1`, `"crash_temp_files":[".account-crashed.json"]`} {
		if !strings.Contains(body, want) {
			t.Fatalf("expected response body to contain %s, got %s", want, body)
		}
	}
}

func TestLocalAccountStoreBackupValidateEndpointRejectsNonLoopbackRemoteAddr(t *testing.T) {
	validator := &stubAccountStoreBackupValidator{summary: map[string]any{"account_count": 1}}
	mux := RegisterLocalAccountStoreBackupValidateEndpoint(NewPprofMux("gamed"), validator.ValidateBackup)

	req := httptest.NewRequest(http.MethodPost, "/local/account-store/backup/validate", strings.NewReader(`{"src_dir":"/tmp/account-backup"}`))
	req.RemoteAddr = "203.0.113.10:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected status %d, got %d", http.StatusForbidden, rec.Code)
	}
	if validator.calls != 0 {
		t.Fatalf("expected validate callback not to be called, got %d", validator.calls)
	}
}

func TestLocalAccountStoreBackupValidateEndpointRejectsInvalidBody(t *testing.T) {
	validator := &stubAccountStoreBackupValidator{summary: map[string]any{"account_count": 1}}
	mux := RegisterLocalAccountStoreBackupValidateEndpoint(NewPprofMux("gamed"), validator.ValidateBackup)

	for _, body := range []string{``, `{"src_dir":"   "}`, `{"src_dir":"/tmp/account-backup","extra":true}`, `{"src_dir":"/tmp/account-backup"} {}`} {
		t.Run(body, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/local/account-store/backup/validate", strings.NewReader(body))
			req.RemoteAddr = "127.0.0.1:12345"
			rec := httptest.NewRecorder()

			mux.ServeHTTP(rec, req)

			if rec.Code != http.StatusBadRequest {
				t.Fatalf("expected status %d, got %d", http.StatusBadRequest, rec.Code)
			}
		})
	}
	if validator.calls != 0 {
		t.Fatalf("expected validate callback not to be called, got %d", validator.calls)
	}
}

func TestLocalAccountStoreBackupValidateEndpointRejectsOversizedBody(t *testing.T) {
	validator := &stubAccountStoreBackupValidator{summary: map[string]any{"account_count": 1}}
	mux := RegisterLocalAccountStoreBackupValidateEndpoint(NewPprofMux("gamed"), validator.ValidateBackup)
	body := `{"src_dir":"` + strings.Repeat("a", 4097) + `"}`

	req := httptest.NewRequest(http.MethodPost, "/local/account-store/backup/validate", strings.NewReader(body))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("expected status %d, got %d", http.StatusRequestEntityTooLarge, rec.Code)
	}
	if validator.calls != 0 {
		t.Fatalf("expected validate callback not to be called, got %d", validator.calls)
	}
}

func TestLocalAccountStoreBackupValidateEndpointReportsValidationFailure(t *testing.T) {
	validator := &stubAccountStoreBackupValidator{err: errStubAccountStoreInvalid}
	mux := RegisterLocalAccountStoreBackupValidateEndpoint(NewPprofMux("gamed"), validator.ValidateBackup)

	req := httptest.NewRequest(http.MethodPost, "/local/account-store/backup/validate", strings.NewReader(`{"src_dir":"/tmp/account-backup"}`))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusConflict {
		t.Fatalf("expected status %d, got %d", http.StatusConflict, rec.Code)
	}
	if validator.calls != 1 {
		t.Fatalf("expected validate callback to be called once, got %d", validator.calls)
	}
}

func TestLocalAccountStoreBackupValidateEndpointRejectsWrongMethod(t *testing.T) {
	validator := &stubAccountStoreBackupValidator{summary: map[string]any{"account_count": 1}}
	mux := RegisterLocalAccountStoreBackupValidateEndpoint(NewPprofMux("gamed"), validator.ValidateBackup)

	req := httptest.NewRequest(http.MethodGet, "/local/account-store/backup/validate", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected status %d, got %d", http.StatusMethodNotAllowed, rec.Code)
	}
	if validator.calls != 0 {
		t.Fatalf("expected validate callback not to be called, got %d", validator.calls)
	}
}

func TestLocalAccountStoreRestoreEndpointRestoresFromLoopbackRequestedDirectory(t *testing.T) {
	restorer := &stubAccountStoreRestorer{summary: map[string]any{"account_count": 2, "character_count": 3, "logins": []string{"alpha", "zeta"}}}
	mux := RegisterLocalAccountStoreRestoreEndpoint(NewPprofMux("gamed"), restorer.Restore)

	req := httptest.NewRequest(http.MethodPost, "/local/account-store/restore", strings.NewReader(`{"src_dir":"/tmp/account-backup"}`))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, rec.Code)
	}
	if restorer.calls != 1 || restorer.srcDir != "/tmp/account-backup" {
		t.Fatalf("expected restore callback once with requested src dir, calls=%d src=%q", restorer.calls, restorer.srcDir)
	}
	body := rec.Body.String()
	for _, want := range []string{`"account_count":2`, `"character_count":3`, `"logins":["alpha","zeta"]`} {
		if !strings.Contains(body, want) {
			t.Fatalf("expected response body to contain %s, got %s", want, body)
		}
	}
	if got := rec.Header().Get("Content-Type"); !strings.HasPrefix(got, "application/json") {
		t.Fatalf("expected JSON content type, got %q", got)
	}
}

func TestLocalAccountStoreRestoreEndpointRejectsNonLoopbackRemoteAddr(t *testing.T) {
	restorer := &stubAccountStoreRestorer{summary: map[string]any{"account_count": 1}}
	mux := RegisterLocalAccountStoreRestoreEndpoint(NewPprofMux("gamed"), restorer.Restore)

	req := httptest.NewRequest(http.MethodPost, "/local/account-store/restore", strings.NewReader(`{"src_dir":"/tmp/account-backup"}`))
	req.RemoteAddr = "203.0.113.10:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected status %d, got %d", http.StatusForbidden, rec.Code)
	}
	if restorer.calls != 0 {
		t.Fatalf("expected restore callback not to be called, got %d", restorer.calls)
	}
}

func TestLocalAccountStoreRestoreEndpointRejectsInvalidBody(t *testing.T) {
	restorer := &stubAccountStoreRestorer{summary: map[string]any{"account_count": 1}}
	mux := RegisterLocalAccountStoreRestoreEndpoint(NewPprofMux("gamed"), restorer.Restore)

	for _, body := range []string{``, `{"src_dir":"   "}`, `{"src_dir":"/tmp/account-backup","extra":true}`, `{"src_dir":"/tmp/account-backup"} {}`} {
		t.Run(body, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/local/account-store/restore", strings.NewReader(body))
			req.RemoteAddr = "127.0.0.1:12345"
			rec := httptest.NewRecorder()

			mux.ServeHTTP(rec, req)

			if rec.Code != http.StatusBadRequest {
				t.Fatalf("expected status %d, got %d", http.StatusBadRequest, rec.Code)
			}
		})
	}
	if restorer.calls != 0 {
		t.Fatalf("expected restore callback not to be called, got %d", restorer.calls)
	}
}

func TestLocalAccountStoreRestoreEndpointRejectsOversizedBody(t *testing.T) {
	restorer := &stubAccountStoreRestorer{summary: map[string]any{"account_count": 1}}
	mux := RegisterLocalAccountStoreRestoreEndpoint(NewPprofMux("gamed"), restorer.Restore)
	body := `{"src_dir":"` + strings.Repeat("a", 4097) + `"}`

	req := httptest.NewRequest(http.MethodPost, "/local/account-store/restore", strings.NewReader(body))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("expected status %d, got %d", http.StatusRequestEntityTooLarge, rec.Code)
	}
	if restorer.calls != 0 {
		t.Fatalf("expected restore callback not to be called, got %d", restorer.calls)
	}
}

func TestLocalAccountStoreRestoreEndpointReportsRestoreFailure(t *testing.T) {
	restorer := &stubAccountStoreRestorer{err: errStubAccountStoreInvalid}
	mux := RegisterLocalAccountStoreRestoreEndpoint(NewPprofMux("gamed"), restorer.Restore)

	req := httptest.NewRequest(http.MethodPost, "/local/account-store/restore", strings.NewReader(`{"src_dir":"/tmp/account-backup"}`))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusConflict {
		t.Fatalf("expected status %d, got %d", http.StatusConflict, rec.Code)
	}
	if restorer.calls != 1 {
		t.Fatalf("expected restore callback to be called once, got %d", restorer.calls)
	}
}

func TestLocalAccountStoreRestoreEndpointRejectsWrongMethod(t *testing.T) {
	restorer := &stubAccountStoreRestorer{summary: map[string]any{"account_count": 1}}
	mux := RegisterLocalAccountStoreRestoreEndpoint(NewPprofMux("gamed"), restorer.Restore)

	req := httptest.NewRequest(http.MethodGet, "/local/account-store/restore", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected status %d, got %d", http.StatusMethodNotAllowed, rec.Code)
	}
	if restorer.calls != 0 {
		t.Fatalf("expected restore callback not to be called, got %d", restorer.calls)
	}
}

func TestLocalLoginTicketStoreBackupEndpointBacksUpToLoopbackRequestedDirectory(t *testing.T) {
	backer := &stubLoginTicketStoreBacker{summary: map[string]any{"ticket_count": 2, "character_count": 3, "logins": []string{"alpha", "zeta"}, "login_keys": []uint32{0x01000000, 0x02000000}}}
	mux := RegisterLocalLoginTicketStoreBackupEndpoint(NewPprofMux("gamed"), backer.Backup)

	req := httptest.NewRequest(http.MethodPost, "/local/login-tickets/backup", strings.NewReader(`{"dst_dir":"/tmp/login-ticket-backup"}`))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, rec.Code)
	}
	if backer.calls != 1 || backer.dstDir != "/tmp/login-ticket-backup" {
		t.Fatalf("expected backup callback once with requested dst dir, calls=%d dst=%q", backer.calls, backer.dstDir)
	}
	body := rec.Body.String()
	for _, want := range []string{`"ticket_count":2`, `"character_count":3`, `"logins":["alpha","zeta"]`, `"login_keys":[16777216,33554432]`} {
		if !strings.Contains(body, want) {
			t.Fatalf("expected response body to contain %s, got %s", want, body)
		}
	}
}

func TestLocalLoginTicketStoreBackupEndpointRejectsNonLoopbackRemoteAddr(t *testing.T) {
	backer := &stubLoginTicketStoreBacker{summary: map[string]any{"ticket_count": 1}}
	mux := RegisterLocalLoginTicketStoreBackupEndpoint(NewPprofMux("gamed"), backer.Backup)

	req := httptest.NewRequest(http.MethodPost, "/local/login-tickets/backup", strings.NewReader(`{"dst_dir":"/tmp/login-ticket-backup"}`))
	req.RemoteAddr = "203.0.113.10:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected status %d, got %d", http.StatusForbidden, rec.Code)
	}
	if backer.calls != 0 {
		t.Fatalf("expected backup callback not to be called, got %d", backer.calls)
	}
}

func TestLocalLoginTicketStoreBackupValidateEndpointDryRunsLoopbackRequestedSource(t *testing.T) {
	validator := &stubLoginTicketStoreBackupValidator{summary: map[string]any{"ticket_count": 2, "character_count": 3, "logins": []string{"alpha", "zeta"}, "login_keys": []uint32{0x01000000, 0x02000000}, "crash_temp_count": 1, "crash_temp_files": []string{".ticket-crashed.json"}}}
	mux := RegisterLocalLoginTicketStoreBackupValidateEndpoint(NewPprofMux("gamed"), validator.ValidateBackup)

	req := httptest.NewRequest(http.MethodPost, "/local/login-tickets/backup/validate", strings.NewReader(`{"src_dir":"/tmp/login-ticket-backup"}`))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, rec.Code)
	}
	if validator.calls != 1 || validator.srcDir != "/tmp/login-ticket-backup" {
		t.Fatalf("expected validate callback once with requested src dir, calls=%d src=%q", validator.calls, validator.srcDir)
	}
}

func TestLocalLoginTicketStoreRestoreEndpointRestoresFromLoopbackRequestedSource(t *testing.T) {
	restorer := &stubLoginTicketStoreRestorer{summary: map[string]any{"ticket_count": 2, "character_count": 3, "logins": []string{"alpha", "zeta"}, "login_keys": []uint32{0x01000000, 0x02000000}}}
	mux := RegisterLocalLoginTicketStoreRestoreEndpoint(NewPprofMux("gamed"), restorer.Restore)

	req := httptest.NewRequest(http.MethodPost, "/local/login-tickets/restore", strings.NewReader(`{"src_dir":"/tmp/login-ticket-backup"}`))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, rec.Code)
	}
	if restorer.calls != 1 || restorer.srcDir != "/tmp/login-ticket-backup" {
		t.Fatalf("expected restore callback once with requested src dir, calls=%d src=%q", restorer.calls, restorer.srcDir)
	}
}

func TestLocalLoginTicketStoreRestoreEndpointRejectsNonLoopbackRemoteAddr(t *testing.T) {
	restorer := &stubLoginTicketStoreRestorer{summary: map[string]any{"ticket_count": 1}}
	mux := RegisterLocalLoginTicketStoreRestoreEndpoint(NewPprofMux("gamed"), restorer.Restore)

	req := httptest.NewRequest(http.MethodPost, "/local/login-tickets/restore", strings.NewReader(`{"src_dir":"/tmp/login-ticket-backup"}`))
	req.RemoteAddr = "203.0.113.10:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected status %d, got %d", http.StatusForbidden, rec.Code)
	}
	if restorer.calls != 0 {
		t.Fatalf("expected restore callback not to be called, got %d", restorer.calls)
	}
}

func TestLocalLoginTicketStoreValidateEndpointReturnsSummaryForLoopbackPost(t *testing.T) {
	validator := &stubLoginTicketStoreValidator{summary: map[string]any{"ticket_count": 2, "character_count": 5, "empty_character_slot_count": 1, "logins": []string{"alpha", "zeta"}, "login_keys": []uint32{0x01000000, 0x02000000}, "crash_temp_count": 1, "crash_temp_files": []string{".ticket-crashed.json"}}}
	mux := RegisterLocalLoginTicketStoreValidateEndpoint(NewPprofMux("gamed"), validator.Validate)

	req := httptest.NewRequest(http.MethodPost, "/local/login-tickets/validate", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, rec.Code)
	}
	if validator.calls != 1 {
		t.Fatalf("expected validator to be called once, got %d", validator.calls)
	}
	body := rec.Body.String()
	for _, want := range []string{`"ticket_count":2`, `"character_count":5`, `"empty_character_slot_count":1`, `"logins":["alpha","zeta"]`, `"login_keys":[16777216,33554432]`, `"crash_temp_count":1`, `"crash_temp_files":[".ticket-crashed.json"]`} {
		if !strings.Contains(body, want) {
			t.Fatalf("expected response body to contain %s, got %s", want, body)
		}
	}
	if got := rec.Header().Get("Content-Type"); !strings.HasPrefix(got, "application/json") {
		t.Fatalf("expected JSON content type, got %q", got)
	}
}

func TestLocalLoginTicketStoreValidateEndpointRejectsNonLoopbackRemoteAddr(t *testing.T) {
	validator := &stubLoginTicketStoreValidator{summary: map[string]any{"ticket_count": 1}}
	mux := RegisterLocalLoginTicketStoreValidateEndpoint(NewPprofMux("gamed"), validator.Validate)

	req := httptest.NewRequest(http.MethodPost, "/local/login-tickets/validate", nil)
	req.RemoteAddr = "203.0.113.10:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected status %d, got %d", http.StatusForbidden, rec.Code)
	}
	if validator.calls != 0 {
		t.Fatalf("expected validator not to be called, got %d", validator.calls)
	}
}

func TestLocalLoginTicketStoreValidateEndpointRejectsWrongMethod(t *testing.T) {
	validator := &stubLoginTicketStoreValidator{summary: map[string]any{"ticket_count": 1}}
	mux := RegisterLocalLoginTicketStoreValidateEndpoint(NewPprofMux("gamed"), validator.Validate)

	req := httptest.NewRequest(http.MethodGet, "/local/login-tickets/validate", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected status %d, got %d", http.StatusMethodNotAllowed, rec.Code)
	}
	if validator.calls != 0 {
		t.Fatalf("expected validator not to be called, got %d", validator.calls)
	}
}

func TestLocalLoginTicketStoreValidateEndpointRejectsUnexpectedBody(t *testing.T) {
	validator := &stubLoginTicketStoreValidator{summary: map[string]any{"ticket_count": 1}}
	mux := RegisterLocalLoginTicketStoreValidateEndpoint(NewPprofMux("gamed"), validator.Validate)

	req := httptest.NewRequest(http.MethodPost, "/local/login-tickets/validate", strings.NewReader(`{"confirm":true}`))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected status %d, got %d", http.StatusBadRequest, rec.Code)
	}
	if validator.calls != 0 {
		t.Fatalf("expected validator not to be called, got %d", validator.calls)
	}
}

func TestLocalLoginTicketStoreValidateEndpointRejectsOversizedBody(t *testing.T) {
	validator := &stubLoginTicketStoreValidator{summary: map[string]any{"ticket_count": 1}}
	mux := RegisterLocalLoginTicketStoreValidateEndpoint(NewPprofMux("gamed"), validator.Validate)

	req := httptest.NewRequest(http.MethodPost, "/local/login-tickets/validate", strings.NewReader(strings.Repeat(" ", maxLocalAccountStoreMutationBodyBytes+1)))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("expected status %d, got %d", http.StatusRequestEntityTooLarge, rec.Code)
	}
	if validator.calls != 0 {
		t.Fatalf("expected validator not to be called, got %d", validator.calls)
	}
}

func TestLocalLoginTicketStoreValidateEndpointReportsValidationFailure(t *testing.T) {
	validator := &stubLoginTicketStoreValidator{err: errStubLoginTicketStoreInvalid}
	mux := RegisterLocalLoginTicketStoreValidateEndpoint(NewPprofMux("gamed"), validator.Validate)

	req := httptest.NewRequest(http.MethodPost, "/local/login-tickets/validate", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusConflict {
		t.Fatalf("expected status %d, got %d", http.StatusConflict, rec.Code)
	}
	if validator.calls != 1 {
		t.Fatalf("expected validator to be called once, got %d", validator.calls)
	}
}

func TestLocalLoginTicketStoreCrashTempCleanupEndpointReturnsSummaryForLoopbackPost(t *testing.T) {
	cleaner := &stubLoginTicketStoreCrashTempCleaner{summary: map[string]any{"ticket_count": 2, "logins": []string{"alpha", "zeta"}, "login_keys": []uint32{0x01000000, 0x02000000}}}
	mux := RegisterLocalLoginTicketStoreCrashTempCleanupEndpoint(NewPprofMux("gamed"), cleaner.Cleanup)

	req := httptest.NewRequest(http.MethodPost, "/local/login-tickets/crash-temps/cleanup", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, rec.Code)
	}
	if cleaner.calls != 1 {
		t.Fatalf("expected cleaner to be called once, got %d", cleaner.calls)
	}
	body := rec.Body.String()
	for _, want := range []string{`"ticket_count":2`, `"logins":["alpha","zeta"]`, `"login_keys":[16777216,33554432]`} {
		if !strings.Contains(body, want) {
			t.Fatalf("expected response body to contain %s, got %s", want, body)
		}
	}
	if got := rec.Header().Get("Content-Type"); !strings.HasPrefix(got, "application/json") {
		t.Fatalf("expected JSON content type, got %q", got)
	}
}

func TestLocalLoginTicketStoreCrashTempCleanupEndpointRejectsNonLoopbackRemoteAddr(t *testing.T) {
	cleaner := &stubLoginTicketStoreCrashTempCleaner{summary: map[string]any{"ticket_count": 1}}
	mux := RegisterLocalLoginTicketStoreCrashTempCleanupEndpoint(NewPprofMux("gamed"), cleaner.Cleanup)

	req := httptest.NewRequest(http.MethodPost, "/local/login-tickets/crash-temps/cleanup", nil)
	req.RemoteAddr = "203.0.113.10:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected status %d, got %d", http.StatusForbidden, rec.Code)
	}
	if cleaner.calls != 0 {
		t.Fatalf("expected cleaner not to be called, got %d", cleaner.calls)
	}
}

func TestLocalLoginTicketStoreCrashTempCleanupEndpointRejectsWrongMethod(t *testing.T) {
	cleaner := &stubLoginTicketStoreCrashTempCleaner{summary: map[string]any{"ticket_count": 1}}
	mux := RegisterLocalLoginTicketStoreCrashTempCleanupEndpoint(NewPprofMux("gamed"), cleaner.Cleanup)

	req := httptest.NewRequest(http.MethodGet, "/local/login-tickets/crash-temps/cleanup", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected status %d, got %d", http.StatusMethodNotAllowed, rec.Code)
	}
	if cleaner.calls != 0 {
		t.Fatalf("expected cleaner not to be called, got %d", cleaner.calls)
	}
}

func TestLocalLoginTicketStoreCrashTempCleanupEndpointRejectsUnexpectedBody(t *testing.T) {
	cleaner := &stubLoginTicketStoreCrashTempCleaner{summary: map[string]any{"ticket_count": 1}}
	mux := RegisterLocalLoginTicketStoreCrashTempCleanupEndpoint(NewPprofMux("gamed"), cleaner.Cleanup)

	req := httptest.NewRequest(http.MethodPost, "/local/login-tickets/crash-temps/cleanup", strings.NewReader(`{"confirm":true}`))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected status %d, got %d", http.StatusBadRequest, rec.Code)
	}
	if cleaner.calls != 0 {
		t.Fatalf("expected cleaner not to be called, got %d", cleaner.calls)
	}
}

func TestLocalLoginTicketStoreCrashTempCleanupEndpointRejectsOversizedBody(t *testing.T) {
	cleaner := &stubLoginTicketStoreCrashTempCleaner{summary: map[string]any{"ticket_count": 1}}
	mux := RegisterLocalLoginTicketStoreCrashTempCleanupEndpoint(NewPprofMux("gamed"), cleaner.Cleanup)

	req := httptest.NewRequest(http.MethodPost, "/local/login-tickets/crash-temps/cleanup", strings.NewReader(strings.Repeat(" ", maxLocalAccountStoreMutationBodyBytes+1)))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("expected status %d, got %d", http.StatusRequestEntityTooLarge, rec.Code)
	}
	if cleaner.calls != 0 {
		t.Fatalf("expected cleaner not to be called, got %d", cleaner.calls)
	}
}

func TestLocalLoginTicketStoreCrashTempCleanupEndpointReportsCleanupFailure(t *testing.T) {
	cleaner := &stubLoginTicketStoreCrashTempCleaner{err: errStubLoginTicketStoreInvalid}
	mux := RegisterLocalLoginTicketStoreCrashTempCleanupEndpoint(NewPprofMux("gamed"), cleaner.Cleanup)

	req := httptest.NewRequest(http.MethodPost, "/local/login-tickets/crash-temps/cleanup", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusConflict {
		t.Fatalf("expected status %d, got %d", http.StatusConflict, rec.Code)
	}
	if cleaner.calls != 1 {
		t.Fatalf("expected cleaner to be called once, got %d", cleaner.calls)
	}
}

func TestLocalLoginTicketStoreIssuedBeforePreviewEndpointReturnsSummaryForLoopbackPost(t *testing.T) {
	previewer := &stubLoginTicketStoreIssuedBeforePreviewer{summary: map[string]any{"stale_count": 1, "stale_logins": []string{"old"}, "stale_login_keys": []uint32{0x01000000}, "current": map[string]any{"ticket_count": 2, "logins": []string{"new", "old"}, "login_keys": []uint32{0x02000000, 0x01000000}}}}
	mux := RegisterLocalLoginTicketStoreIssuedBeforePreviewEndpoint(NewPprofMux("gamed"), previewer.PreviewIssuedBefore)

	req := httptest.NewRequest(http.MethodPost, "/local/login-tickets/issued-before/preview", strings.NewReader(`{"issued_before":"2026-04-17T11:00:00Z"}`))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, rec.Code)
	}
	if previewer.calls != 1 {
		t.Fatalf("expected previewer to be called once, got %d", previewer.calls)
	}
	wantCutoff := time.Date(2026, 4, 17, 11, 0, 0, 0, time.UTC)
	if !previewer.issuedBefore.Equal(wantCutoff) {
		t.Fatalf("unexpected issued-before cutoff: got %s want %s", previewer.issuedBefore, wantCutoff)
	}
	body := rec.Body.String()
	for _, want := range []string{`"stale_count":1`, `"stale_logins":["old"]`, `"stale_login_keys":[16777216]`, `"ticket_count":2`, `"logins":["new","old"]`} {
		if !strings.Contains(body, want) {
			t.Fatalf("expected response body to contain %s, got %s", want, body)
		}
	}
	if got := rec.Header().Get("Content-Type"); !strings.HasPrefix(got, "application/json") {
		t.Fatalf("expected JSON content type, got %q", got)
	}
}

func TestLocalLoginTicketStoreIssuedBeforePreviewEndpointRejectsNonLoopbackRemoteAddr(t *testing.T) {
	previewer := &stubLoginTicketStoreIssuedBeforePreviewer{summary: map[string]any{"stale_count": 1}}
	mux := RegisterLocalLoginTicketStoreIssuedBeforePreviewEndpoint(NewPprofMux("gamed"), previewer.PreviewIssuedBefore)

	req := httptest.NewRequest(http.MethodPost, "/local/login-tickets/issued-before/preview", strings.NewReader(`{"issued_before":"2026-04-17T11:00:00Z"}`))
	req.RemoteAddr = "203.0.113.10:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected status %d, got %d", http.StatusForbidden, rec.Code)
	}
	if previewer.calls != 0 {
		t.Fatalf("expected previewer not to be called, got %d", previewer.calls)
	}
}

func TestLocalLoginTicketStoreIssuedBeforePreviewEndpointRejectsWrongMethod(t *testing.T) {
	previewer := &stubLoginTicketStoreIssuedBeforePreviewer{summary: map[string]any{"stale_count": 1}}
	mux := RegisterLocalLoginTicketStoreIssuedBeforePreviewEndpoint(NewPprofMux("gamed"), previewer.PreviewIssuedBefore)

	req := httptest.NewRequest(http.MethodGet, "/local/login-tickets/issued-before/preview", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected status %d, got %d", http.StatusMethodNotAllowed, rec.Code)
	}
	if previewer.calls != 0 {
		t.Fatalf("expected previewer not to be called, got %d", previewer.calls)
	}
}

func TestLocalLoginTicketStoreIssuedBeforePreviewEndpointRejectsInvalidBody(t *testing.T) {
	previewer := &stubLoginTicketStoreIssuedBeforePreviewer{summary: map[string]any{"stale_count": 1}}
	mux := RegisterLocalLoginTicketStoreIssuedBeforePreviewEndpoint(NewPprofMux("gamed"), previewer.PreviewIssuedBefore)

	for _, body := range []string{``, `{"issued_before":""}`, `{"issued_before":"not-time"}`, `{"issued_before":"2026-04-17T11:00:00Z","extra":true}`, `{"issued_before":"2026-04-17T11:00:00Z"} {}`} {
		t.Run(body, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/local/login-tickets/issued-before/preview", strings.NewReader(body))
			req.RemoteAddr = "127.0.0.1:12345"
			rec := httptest.NewRecorder()

			mux.ServeHTTP(rec, req)

			if rec.Code != http.StatusBadRequest {
				t.Fatalf("expected status %d, got %d", http.StatusBadRequest, rec.Code)
			}
		})
	}
	if previewer.calls != 0 {
		t.Fatalf("expected previewer not to be called, got %d", previewer.calls)
	}
}

func TestLocalLoginTicketStoreIssuedBeforePreviewEndpointRejectsOversizedBody(t *testing.T) {
	previewer := &stubLoginTicketStoreIssuedBeforePreviewer{summary: map[string]any{"stale_count": 1}}
	mux := RegisterLocalLoginTicketStoreIssuedBeforePreviewEndpoint(NewPprofMux("gamed"), previewer.PreviewIssuedBefore)
	body := `{"issued_before":"` + strings.Repeat("a", 4097) + `"}`

	req := httptest.NewRequest(http.MethodPost, "/local/login-tickets/issued-before/preview", strings.NewReader(body))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("expected status %d, got %d", http.StatusRequestEntityTooLarge, rec.Code)
	}
	if previewer.calls != 0 {
		t.Fatalf("expected previewer not to be called, got %d", previewer.calls)
	}
}

func TestLocalLoginTicketStoreIssuedBeforePreviewEndpointReportsPreviewFailure(t *testing.T) {
	previewer := &stubLoginTicketStoreIssuedBeforePreviewer{err: errStubLoginTicketStoreInvalid}
	mux := RegisterLocalLoginTicketStoreIssuedBeforePreviewEndpoint(NewPprofMux("gamed"), previewer.PreviewIssuedBefore)

	req := httptest.NewRequest(http.MethodPost, "/local/login-tickets/issued-before/preview", strings.NewReader(`{"issued_before":"2026-04-17T11:00:00Z"}`))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusConflict {
		t.Fatalf("expected status %d, got %d", http.StatusConflict, rec.Code)
	}
	if previewer.calls != 1 {
		t.Fatalf("expected previewer to be called once, got %d", previewer.calls)
	}
}

func TestLocalLoginTicketStoreIssuedBeforeCleanupEndpointReturnsSummaryForLoopbackPost(t *testing.T) {
	cleaner := &stubLoginTicketStoreIssuedBeforeCleaner{summary: map[string]any{"removed_count": 1, "removed_logins": []string{"old"}, "removed_login_keys": []uint32{0x01000000}, "remaining": map[string]any{"ticket_count": 1, "logins": []string{"new"}, "login_keys": []uint32{0x02000000}}}}
	mux := RegisterLocalLoginTicketStoreIssuedBeforeCleanupEndpoint(NewPprofMux("gamed"), cleaner.CleanupIssuedBefore)

	req := httptest.NewRequest(http.MethodPost, "/local/login-tickets/issued-before/cleanup", strings.NewReader(`{"issued_before":"2026-04-17T11:00:00Z"}`))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, rec.Code)
	}
	if cleaner.calls != 1 {
		t.Fatalf("expected cleaner to be called once, got %d", cleaner.calls)
	}
	wantCutoff := time.Date(2026, 4, 17, 11, 0, 0, 0, time.UTC)
	if !cleaner.issuedBefore.Equal(wantCutoff) {
		t.Fatalf("unexpected issued-before cutoff: got %s want %s", cleaner.issuedBefore, wantCutoff)
	}
	body := rec.Body.String()
	for _, want := range []string{`"removed_count":1`, `"removed_logins":["old"]`, `"removed_login_keys":[16777216]`, `"ticket_count":1`, `"logins":["new"]`} {
		if !strings.Contains(body, want) {
			t.Fatalf("expected response body to contain %s, got %s", want, body)
		}
	}
	if got := rec.Header().Get("Content-Type"); !strings.HasPrefix(got, "application/json") {
		t.Fatalf("expected JSON content type, got %q", got)
	}
}

func TestLocalLoginTicketStoreIssuedBeforeCleanupEndpointRejectsNonLoopbackRemoteAddr(t *testing.T) {
	cleaner := &stubLoginTicketStoreIssuedBeforeCleaner{summary: map[string]any{"removed_count": 1}}
	mux := RegisterLocalLoginTicketStoreIssuedBeforeCleanupEndpoint(NewPprofMux("gamed"), cleaner.CleanupIssuedBefore)

	req := httptest.NewRequest(http.MethodPost, "/local/login-tickets/issued-before/cleanup", strings.NewReader(`{"issued_before":"2026-04-17T11:00:00Z"}`))
	req.RemoteAddr = "203.0.113.10:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected status %d, got %d", http.StatusForbidden, rec.Code)
	}
	if cleaner.calls != 0 {
		t.Fatalf("expected cleaner not to be called, got %d", cleaner.calls)
	}
}

func TestLocalLoginTicketStoreIssuedBeforeCleanupEndpointRejectsWrongMethod(t *testing.T) {
	cleaner := &stubLoginTicketStoreIssuedBeforeCleaner{summary: map[string]any{"removed_count": 1}}
	mux := RegisterLocalLoginTicketStoreIssuedBeforeCleanupEndpoint(NewPprofMux("gamed"), cleaner.CleanupIssuedBefore)

	req := httptest.NewRequest(http.MethodGet, "/local/login-tickets/issued-before/cleanup", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected status %d, got %d", http.StatusMethodNotAllowed, rec.Code)
	}
	if cleaner.calls != 0 {
		t.Fatalf("expected cleaner not to be called, got %d", cleaner.calls)
	}
}

func TestLocalLoginTicketStoreIssuedBeforeCleanupEndpointRejectsInvalidBody(t *testing.T) {
	cleaner := &stubLoginTicketStoreIssuedBeforeCleaner{summary: map[string]any{"removed_count": 1}}
	mux := RegisterLocalLoginTicketStoreIssuedBeforeCleanupEndpoint(NewPprofMux("gamed"), cleaner.CleanupIssuedBefore)

	for _, body := range []string{``, `{"issued_before":""}`, `{"issued_before":"not-time"}`, `{"issued_before":"2026-04-17T11:00:00Z","extra":true}`, `{"issued_before":"2026-04-17T11:00:00Z"} {}`} {
		t.Run(body, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/local/login-tickets/issued-before/cleanup", strings.NewReader(body))
			req.RemoteAddr = "127.0.0.1:12345"
			rec := httptest.NewRecorder()

			mux.ServeHTTP(rec, req)

			if rec.Code != http.StatusBadRequest {
				t.Fatalf("expected status %d, got %d", http.StatusBadRequest, rec.Code)
			}
		})
	}
	if cleaner.calls != 0 {
		t.Fatalf("expected cleaner not to be called, got %d", cleaner.calls)
	}
}

func TestLocalLoginTicketStoreIssuedBeforeCleanupEndpointRejectsOversizedBody(t *testing.T) {
	cleaner := &stubLoginTicketStoreIssuedBeforeCleaner{summary: map[string]any{"removed_count": 1}}
	mux := RegisterLocalLoginTicketStoreIssuedBeforeCleanupEndpoint(NewPprofMux("gamed"), cleaner.CleanupIssuedBefore)
	body := `{"issued_before":"` + strings.Repeat("a", 4097) + `"}`

	req := httptest.NewRequest(http.MethodPost, "/local/login-tickets/issued-before/cleanup", strings.NewReader(body))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("expected status %d, got %d", http.StatusRequestEntityTooLarge, rec.Code)
	}
	if cleaner.calls != 0 {
		t.Fatalf("expected cleaner not to be called, got %d", cleaner.calls)
	}
}

func TestLocalLoginTicketStoreIssuedBeforeCleanupEndpointReportsCleanupFailure(t *testing.T) {
	cleaner := &stubLoginTicketStoreIssuedBeforeCleaner{err: errStubLoginTicketStoreInvalid}
	mux := RegisterLocalLoginTicketStoreIssuedBeforeCleanupEndpoint(NewPprofMux("gamed"), cleaner.CleanupIssuedBefore)

	req := httptest.NewRequest(http.MethodPost, "/local/login-tickets/issued-before/cleanup", strings.NewReader(`{"issued_before":"2026-04-17T11:00:00Z"}`))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusConflict {
		t.Fatalf("expected status %d, got %d", http.StatusConflict, rec.Code)
	}
	if cleaner.calls != 1 {
		t.Fatalf("expected cleaner to be called once, got %d", cleaner.calls)
	}
}

func TestLocalItemTemplateStoreValidateEndpointReturnsSummaryForLoopbackPost(t *testing.T) {
	validator := &stubItemTemplateStoreValidator{summary: map[string]any{"template_count": 2, "vnums": []uint32{11200, 27001}, "crash_temp_count": 1, "crash_temp_files": []string{".item-templates-crashed.json"}}}
	mux := RegisterLocalItemTemplateStoreValidateEndpoint(NewPprofMux("gamed"), validator.Validate)

	req := httptest.NewRequest(http.MethodPost, "/local/item-templates/validate", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, rec.Code)
	}
	if validator.calls != 1 {
		t.Fatalf("expected validator to be called once, got %d", validator.calls)
	}
	body := rec.Body.String()
	for _, want := range []string{`"template_count":2`, `"vnums":[11200,27001]`, `"crash_temp_count":1`, `"crash_temp_files":[".item-templates-crashed.json"]`} {
		if !strings.Contains(body, want) {
			t.Fatalf("expected response body to contain %s, got %s", want, body)
		}
	}
	if got := rec.Header().Get("Content-Type"); !strings.HasPrefix(got, "application/json") {
		t.Fatalf("expected JSON content type, got %q", got)
	}
}

func TestLocalItemTemplateStoreValidateEndpointRejectsNonLoopbackRemoteAddr(t *testing.T) {
	validator := &stubItemTemplateStoreValidator{summary: map[string]any{"template_count": 1}}
	mux := RegisterLocalItemTemplateStoreValidateEndpoint(NewPprofMux("gamed"), validator.Validate)

	req := httptest.NewRequest(http.MethodPost, "/local/item-templates/validate", nil)
	req.RemoteAddr = "203.0.113.10:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected status %d, got %d", http.StatusForbidden, rec.Code)
	}
	if validator.calls != 0 {
		t.Fatalf("expected validator not to be called, got %d", validator.calls)
	}
}

func TestLocalItemTemplateStoreValidateEndpointRejectsWrongMethod(t *testing.T) {
	validator := &stubItemTemplateStoreValidator{summary: map[string]any{"template_count": 1}}
	mux := RegisterLocalItemTemplateStoreValidateEndpoint(NewPprofMux("gamed"), validator.Validate)

	req := httptest.NewRequest(http.MethodGet, "/local/item-templates/validate", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected status %d, got %d", http.StatusMethodNotAllowed, rec.Code)
	}
	if validator.calls != 0 {
		t.Fatalf("expected validator not to be called, got %d", validator.calls)
	}
}

func TestLocalItemTemplateStoreValidateEndpointRejectsUnexpectedBody(t *testing.T) {
	validator := &stubItemTemplateStoreValidator{summary: map[string]any{"template_count": 1}}
	mux := RegisterLocalItemTemplateStoreValidateEndpoint(NewPprofMux("gamed"), validator.Validate)

	req := httptest.NewRequest(http.MethodPost, "/local/item-templates/validate", strings.NewReader(`{"confirm":true}`))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected status %d, got %d", http.StatusBadRequest, rec.Code)
	}
	if validator.calls != 0 {
		t.Fatalf("expected validator not to be called, got %d", validator.calls)
	}
}

func TestLocalItemTemplateStoreValidateEndpointRejectsOversizedBody(t *testing.T) {
	validator := &stubItemTemplateStoreValidator{summary: map[string]any{"template_count": 1}}
	mux := RegisterLocalItemTemplateStoreValidateEndpoint(NewPprofMux("gamed"), validator.Validate)

	req := httptest.NewRequest(http.MethodPost, "/local/item-templates/validate", strings.NewReader(strings.Repeat(" ", maxLocalAccountStoreMutationBodyBytes+1)))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("expected status %d, got %d", http.StatusRequestEntityTooLarge, rec.Code)
	}
	if validator.calls != 0 {
		t.Fatalf("expected validator not to be called, got %d", validator.calls)
	}
}

func TestLocalItemTemplateStoreValidateEndpointReportsValidationFailure(t *testing.T) {
	validator := &stubItemTemplateStoreValidator{err: errStubItemTemplateStoreInvalid}
	mux := RegisterLocalItemTemplateStoreValidateEndpoint(NewPprofMux("gamed"), validator.Validate)

	req := httptest.NewRequest(http.MethodPost, "/local/item-templates/validate", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusConflict {
		t.Fatalf("expected status %d, got %d", http.StatusConflict, rec.Code)
	}
	if validator.calls != 1 {
		t.Fatalf("expected validator to be called once, got %d", validator.calls)
	}
}

func TestLocalStaticActorStoreValidateEndpointReturnsSummaryForLoopbackPost(t *testing.T) {
	validator := &stubStaticActorStoreValidator{summary: map[string]any{"actor_count": 2, "actor_ids": []uint64{7, 9}, "actor_names": []string{"TrainingDummy", "VillageGuard"}, "crash_temp_count": 1, "crash_temp_files": []string{".static-actors-crashed.json"}}}
	mux := RegisterLocalStaticActorStoreValidateEndpoint(NewPprofMux("gamed"), validator.Validate)

	req := httptest.NewRequest(http.MethodPost, "/local/static-actor-store/validate", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, rec.Code)
	}
	if validator.calls != 1 {
		t.Fatalf("expected validator to be called once, got %d", validator.calls)
	}
	body := rec.Body.String()
	for _, want := range []string{`"actor_count":2`, `"actor_ids":[7,9]`, `"actor_names":["TrainingDummy","VillageGuard"]`, `"crash_temp_count":1`, `"crash_temp_files":[".static-actors-crashed.json"]`} {
		if !strings.Contains(body, want) {
			t.Fatalf("expected response body to contain %s, got %s", want, body)
		}
	}
	if got := rec.Header().Get("Content-Type"); !strings.HasPrefix(got, "application/json") {
		t.Fatalf("expected JSON content type, got %q", got)
	}
}

func TestLocalStaticActorStoreValidateEndpointRejectsNonLoopbackRemoteAddr(t *testing.T) {
	validator := &stubStaticActorStoreValidator{summary: map[string]any{"actor_count": 1}}
	mux := RegisterLocalStaticActorStoreValidateEndpoint(NewPprofMux("gamed"), validator.Validate)

	req := httptest.NewRequest(http.MethodPost, "/local/static-actor-store/validate", nil)
	req.RemoteAddr = "203.0.113.10:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected status %d, got %d", http.StatusForbidden, rec.Code)
	}
	if validator.calls != 0 {
		t.Fatalf("expected validator not to be called, got %d", validator.calls)
	}
}

func TestLocalStaticActorStoreValidateEndpointRejectsWrongMethod(t *testing.T) {
	validator := &stubStaticActorStoreValidator{summary: map[string]any{"actor_count": 1}}
	mux := RegisterLocalStaticActorStoreValidateEndpoint(NewPprofMux("gamed"), validator.Validate)

	req := httptest.NewRequest(http.MethodGet, "/local/static-actor-store/validate", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected status %d, got %d", http.StatusMethodNotAllowed, rec.Code)
	}
	if validator.calls != 0 {
		t.Fatalf("expected validator not to be called, got %d", validator.calls)
	}
}

func TestLocalStaticActorStoreValidateEndpointRejectsUnexpectedBody(t *testing.T) {
	validator := &stubStaticActorStoreValidator{summary: map[string]any{"actor_count": 1}}
	mux := RegisterLocalStaticActorStoreValidateEndpoint(NewPprofMux("gamed"), validator.Validate)

	req := httptest.NewRequest(http.MethodPost, "/local/static-actor-store/validate", strings.NewReader(`{"confirm":true}`))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected status %d, got %d", http.StatusBadRequest, rec.Code)
	}
	if validator.calls != 0 {
		t.Fatalf("expected validator not to be called, got %d", validator.calls)
	}
}

func TestLocalStaticActorStoreValidateEndpointRejectsOversizedBody(t *testing.T) {
	validator := &stubStaticActorStoreValidator{summary: map[string]any{"actor_count": 1}}
	mux := RegisterLocalStaticActorStoreValidateEndpoint(NewPprofMux("gamed"), validator.Validate)

	req := httptest.NewRequest(http.MethodPost, "/local/static-actor-store/validate", strings.NewReader(strings.Repeat(" ", maxLocalAccountStoreMutationBodyBytes+1)))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("expected status %d, got %d", http.StatusRequestEntityTooLarge, rec.Code)
	}
	if validator.calls != 0 {
		t.Fatalf("expected validator not to be called, got %d", validator.calls)
	}
}

func TestLocalStaticActorStoreValidateEndpointReportsValidationFailure(t *testing.T) {
	validator := &stubStaticActorStoreValidator{err: errStubStaticActorStoreInvalid}
	mux := RegisterLocalStaticActorStoreValidateEndpoint(NewPprofMux("gamed"), validator.Validate)

	req := httptest.NewRequest(http.MethodPost, "/local/static-actor-store/validate", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusConflict {
		t.Fatalf("expected status %d, got %d", http.StatusConflict, rec.Code)
	}
	if validator.calls != 1 {
		t.Fatalf("expected validator to be called once, got %d", validator.calls)
	}
}

func TestLocalInteractionStoreValidateEndpointReturnsSummaryForLoopbackPost(t *testing.T) {
	validator := &stubInteractionStoreValidator{summary: map[string]any{"definition_count": 2, "definition_keys": []string{"info:lore:alchemist", "talk:npc:village_guard"}, "crash_temp_count": 1, "crash_temp_files": []string{".interaction-definitions-crashed.json"}}}
	mux := RegisterLocalInteractionStoreValidateEndpoint(NewPprofMux("gamed"), validator.Validate)

	req := httptest.NewRequest(http.MethodPost, "/local/interaction-store/validate", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, rec.Code)
	}
	if validator.calls != 1 {
		t.Fatalf("expected validator to be called once, got %d", validator.calls)
	}
	body := rec.Body.String()
	for _, want := range []string{`"definition_count":2`, `"definition_keys":["info:lore:alchemist","talk:npc:village_guard"]`, `"crash_temp_count":1`, `"crash_temp_files":[".interaction-definitions-crashed.json"]`} {
		if !strings.Contains(body, want) {
			t.Fatalf("expected response body to contain %s, got %s", want, body)
		}
	}
	if got := rec.Header().Get("Content-Type"); !strings.HasPrefix(got, "application/json") {
		t.Fatalf("expected JSON content type, got %q", got)
	}
}

func TestLocalInteractionStoreValidateEndpointRejectsNonLoopbackRemoteAddr(t *testing.T) {
	validator := &stubInteractionStoreValidator{summary: map[string]any{"definition_count": 1}}
	mux := RegisterLocalInteractionStoreValidateEndpoint(NewPprofMux("gamed"), validator.Validate)

	req := httptest.NewRequest(http.MethodPost, "/local/interaction-store/validate", nil)
	req.RemoteAddr = "203.0.113.10:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected status %d, got %d", http.StatusForbidden, rec.Code)
	}
	if validator.calls != 0 {
		t.Fatalf("expected validator not to be called, got %d", validator.calls)
	}
}

func TestLocalInteractionStoreValidateEndpointRejectsWrongMethod(t *testing.T) {
	validator := &stubInteractionStoreValidator{summary: map[string]any{"definition_count": 1}}
	mux := RegisterLocalInteractionStoreValidateEndpoint(NewPprofMux("gamed"), validator.Validate)

	req := httptest.NewRequest(http.MethodGet, "/local/interaction-store/validate", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected status %d, got %d", http.StatusMethodNotAllowed, rec.Code)
	}
	if validator.calls != 0 {
		t.Fatalf("expected validator not to be called, got %d", validator.calls)
	}
}

func TestLocalInteractionStoreValidateEndpointRejectsUnexpectedBody(t *testing.T) {
	validator := &stubInteractionStoreValidator{summary: map[string]any{"definition_count": 1}}
	mux := RegisterLocalInteractionStoreValidateEndpoint(NewPprofMux("gamed"), validator.Validate)

	req := httptest.NewRequest(http.MethodPost, "/local/interaction-store/validate", strings.NewReader(`{"confirm":true}`))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected status %d, got %d", http.StatusBadRequest, rec.Code)
	}
	if validator.calls != 0 {
		t.Fatalf("expected validator not to be called, got %d", validator.calls)
	}
}

func TestLocalInteractionStoreValidateEndpointRejectsOversizedBody(t *testing.T) {
	validator := &stubInteractionStoreValidator{summary: map[string]any{"definition_count": 1}}
	mux := RegisterLocalInteractionStoreValidateEndpoint(NewPprofMux("gamed"), validator.Validate)

	req := httptest.NewRequest(http.MethodPost, "/local/interaction-store/validate", strings.NewReader(strings.Repeat(" ", maxLocalAccountStoreMutationBodyBytes+1)))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("expected status %d, got %d", http.StatusRequestEntityTooLarge, rec.Code)
	}
	if validator.calls != 0 {
		t.Fatalf("expected validator not to be called, got %d", validator.calls)
	}
}

func TestLocalInteractionStoreValidateEndpointReportsValidationFailure(t *testing.T) {
	validator := &stubInteractionStoreValidator{err: errStubInteractionStoreInvalid}
	mux := RegisterLocalInteractionStoreValidateEndpoint(NewPprofMux("gamed"), validator.Validate)

	req := httptest.NewRequest(http.MethodPost, "/local/interaction-store/validate", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusConflict {
		t.Fatalf("expected status %d, got %d", http.StatusConflict, rec.Code)
	}
	if validator.calls != 1 {
		t.Fatalf("expected validator to be called once, got %d", validator.calls)
	}
}

func TestLocalItemTemplateStoreCrashTempCleanupEndpointReturnsSummaryForLoopbackPost(t *testing.T) {
	cleaner := &stubItemTemplateStoreCrashTempCleaner{summary: map[string]any{"template_count": 2, "vnums": []uint32{11200, 27001}}}
	mux := RegisterLocalItemTemplateStoreCrashTempCleanupEndpoint(NewPprofMux("gamed"), cleaner.Cleanup)

	req := httptest.NewRequest(http.MethodPost, "/local/item-templates/crash-temps/cleanup", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, rec.Code)
	}
	if cleaner.calls != 1 {
		t.Fatalf("expected cleaner to be called once, got %d", cleaner.calls)
	}
	body := rec.Body.String()
	for _, want := range []string{`"template_count":2`, `"vnums":[11200,27001]`} {
		if !strings.Contains(body, want) {
			t.Fatalf("expected response body to contain %s, got %s", want, body)
		}
	}
	if got := rec.Header().Get("Content-Type"); !strings.HasPrefix(got, "application/json") {
		t.Fatalf("expected JSON content type, got %q", got)
	}
}

func TestLocalItemTemplateStoreCrashTempCleanupEndpointRejectsNonLoopbackRemoteAddr(t *testing.T) {
	cleaner := &stubItemTemplateStoreCrashTempCleaner{summary: map[string]any{"template_count": 1}}
	mux := RegisterLocalItemTemplateStoreCrashTempCleanupEndpoint(NewPprofMux("gamed"), cleaner.Cleanup)

	req := httptest.NewRequest(http.MethodPost, "/local/item-templates/crash-temps/cleanup", nil)
	req.RemoteAddr = "203.0.113.10:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected status %d, got %d", http.StatusForbidden, rec.Code)
	}
	if cleaner.calls != 0 {
		t.Fatalf("expected cleaner not to be called, got %d", cleaner.calls)
	}
}

func TestLocalItemTemplateStoreCrashTempCleanupEndpointRejectsWrongMethod(t *testing.T) {
	cleaner := &stubItemTemplateStoreCrashTempCleaner{summary: map[string]any{"template_count": 1}}
	mux := RegisterLocalItemTemplateStoreCrashTempCleanupEndpoint(NewPprofMux("gamed"), cleaner.Cleanup)

	req := httptest.NewRequest(http.MethodGet, "/local/item-templates/crash-temps/cleanup", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected status %d, got %d", http.StatusMethodNotAllowed, rec.Code)
	}
	if cleaner.calls != 0 {
		t.Fatalf("expected cleaner not to be called, got %d", cleaner.calls)
	}
}

func TestLocalItemTemplateStoreCrashTempCleanupEndpointRejectsUnexpectedBody(t *testing.T) {
	cleaner := &stubItemTemplateStoreCrashTempCleaner{summary: map[string]any{"template_count": 1}}
	mux := RegisterLocalItemTemplateStoreCrashTempCleanupEndpoint(NewPprofMux("gamed"), cleaner.Cleanup)

	req := httptest.NewRequest(http.MethodPost, "/local/item-templates/crash-temps/cleanup", strings.NewReader(`{"confirm":true}`))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected status %d, got %d", http.StatusBadRequest, rec.Code)
	}
	if cleaner.calls != 0 {
		t.Fatalf("expected cleaner not to be called, got %d", cleaner.calls)
	}
}

func TestLocalItemTemplateStoreCrashTempCleanupEndpointRejectsOversizedBody(t *testing.T) {
	cleaner := &stubItemTemplateStoreCrashTempCleaner{summary: map[string]any{"template_count": 1}}
	mux := RegisterLocalItemTemplateStoreCrashTempCleanupEndpoint(NewPprofMux("gamed"), cleaner.Cleanup)

	req := httptest.NewRequest(http.MethodPost, "/local/item-templates/crash-temps/cleanup", strings.NewReader(strings.Repeat(" ", maxLocalAccountStoreMutationBodyBytes+1)))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("expected status %d, got %d", http.StatusRequestEntityTooLarge, rec.Code)
	}
	if cleaner.calls != 0 {
		t.Fatalf("expected cleaner not to be called, got %d", cleaner.calls)
	}
}

func TestLocalItemTemplateStoreCrashTempCleanupEndpointReportsCleanupFailure(t *testing.T) {
	cleaner := &stubItemTemplateStoreCrashTempCleaner{err: errStubItemTemplateStoreInvalid}
	mux := RegisterLocalItemTemplateStoreCrashTempCleanupEndpoint(NewPprofMux("gamed"), cleaner.Cleanup)

	req := httptest.NewRequest(http.MethodPost, "/local/item-templates/crash-temps/cleanup", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusConflict {
		t.Fatalf("expected status %d, got %d", http.StatusConflict, rec.Code)
	}
	if cleaner.calls != 1 {
		t.Fatalf("expected cleaner to be called once, got %d", cleaner.calls)
	}
}

func TestLocalStaticActorStoreCrashTempCleanupEndpointReturnsSummaryForLoopbackPost(t *testing.T) {
	cleaner := &stubStaticActorStoreCrashTempCleaner{summary: map[string]any{"actor_count": 2, "actor_ids": []uint64{7, 9}, "actor_names": []string{"TrainingDummy", "VillageGuard"}}}
	mux := RegisterLocalStaticActorStoreCrashTempCleanupEndpoint(NewPprofMux("gamed"), cleaner.Cleanup)

	req := httptest.NewRequest(http.MethodPost, "/local/static-actor-store/crash-temps/cleanup", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, rec.Code)
	}
	if cleaner.calls != 1 {
		t.Fatalf("expected cleaner to be called once, got %d", cleaner.calls)
	}
	body := rec.Body.String()
	for _, want := range []string{`"actor_count":2`, `"actor_ids":[7,9]`, `"actor_names":["TrainingDummy","VillageGuard"]`} {
		if !strings.Contains(body, want) {
			t.Fatalf("expected response body to contain %s, got %s", want, body)
		}
	}
	if got := rec.Header().Get("Content-Type"); !strings.HasPrefix(got, "application/json") {
		t.Fatalf("expected JSON content type, got %q", got)
	}
}

func TestLocalStaticActorStoreCrashTempCleanupEndpointRejectsNonLoopbackRemoteAddr(t *testing.T) {
	cleaner := &stubStaticActorStoreCrashTempCleaner{summary: map[string]any{"actor_count": 1}}
	mux := RegisterLocalStaticActorStoreCrashTempCleanupEndpoint(NewPprofMux("gamed"), cleaner.Cleanup)

	req := httptest.NewRequest(http.MethodPost, "/local/static-actor-store/crash-temps/cleanup", nil)
	req.RemoteAddr = "203.0.113.10:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected status %d, got %d", http.StatusForbidden, rec.Code)
	}
	if cleaner.calls != 0 {
		t.Fatalf("expected cleaner not to be called, got %d", cleaner.calls)
	}
}

func TestLocalStaticActorStoreCrashTempCleanupEndpointRejectsWrongMethod(t *testing.T) {
	cleaner := &stubStaticActorStoreCrashTempCleaner{summary: map[string]any{"actor_count": 1}}
	mux := RegisterLocalStaticActorStoreCrashTempCleanupEndpoint(NewPprofMux("gamed"), cleaner.Cleanup)

	req := httptest.NewRequest(http.MethodGet, "/local/static-actor-store/crash-temps/cleanup", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected status %d, got %d", http.StatusMethodNotAllowed, rec.Code)
	}
	if cleaner.calls != 0 {
		t.Fatalf("expected cleaner not to be called, got %d", cleaner.calls)
	}
}

func TestLocalStaticActorStoreCrashTempCleanupEndpointRejectsUnexpectedBody(t *testing.T) {
	cleaner := &stubStaticActorStoreCrashTempCleaner{summary: map[string]any{"actor_count": 1}}
	mux := RegisterLocalStaticActorStoreCrashTempCleanupEndpoint(NewPprofMux("gamed"), cleaner.Cleanup)

	req := httptest.NewRequest(http.MethodPost, "/local/static-actor-store/crash-temps/cleanup", strings.NewReader(`{"confirm":true}`))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected status %d, got %d", http.StatusBadRequest, rec.Code)
	}
	if cleaner.calls != 0 {
		t.Fatalf("expected cleaner not to be called, got %d", cleaner.calls)
	}
}

func TestLocalStaticActorStoreCrashTempCleanupEndpointRejectsOversizedBody(t *testing.T) {
	cleaner := &stubStaticActorStoreCrashTempCleaner{summary: map[string]any{"actor_count": 1}}
	mux := RegisterLocalStaticActorStoreCrashTempCleanupEndpoint(NewPprofMux("gamed"), cleaner.Cleanup)

	req := httptest.NewRequest(http.MethodPost, "/local/static-actor-store/crash-temps/cleanup", strings.NewReader(strings.Repeat(" ", maxLocalAccountStoreMutationBodyBytes+1)))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("expected status %d, got %d", http.StatusRequestEntityTooLarge, rec.Code)
	}
	if cleaner.calls != 0 {
		t.Fatalf("expected cleaner not to be called, got %d", cleaner.calls)
	}
}

func TestLocalStaticActorStoreCrashTempCleanupEndpointReportsCleanupFailure(t *testing.T) {
	cleaner := &stubStaticActorStoreCrashTempCleaner{err: errStubStaticActorStoreInvalid}
	mux := RegisterLocalStaticActorStoreCrashTempCleanupEndpoint(NewPprofMux("gamed"), cleaner.Cleanup)

	req := httptest.NewRequest(http.MethodPost, "/local/static-actor-store/crash-temps/cleanup", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusConflict {
		t.Fatalf("expected status %d, got %d", http.StatusConflict, rec.Code)
	}
	if cleaner.calls != 1 {
		t.Fatalf("expected cleaner to be called once, got %d", cleaner.calls)
	}
}

func TestLocalInteractionStoreCrashTempCleanupEndpointReturnsSummaryForLoopbackPost(t *testing.T) {
	cleaner := &stubInteractionStoreCrashTempCleaner{summary: map[string]any{"definition_count": 2, "definition_keys": []string{"info:lore:alchemist", "talk:npc:village_guard"}}}
	mux := RegisterLocalInteractionStoreCrashTempCleanupEndpoint(NewPprofMux("gamed"), cleaner.Cleanup)

	req := httptest.NewRequest(http.MethodPost, "/local/interaction-store/crash-temps/cleanup", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, rec.Code)
	}
	if cleaner.calls != 1 {
		t.Fatalf("expected cleaner to be called once, got %d", cleaner.calls)
	}
	body := rec.Body.String()
	for _, want := range []string{`"definition_count":2`, `"definition_keys":["info:lore:alchemist","talk:npc:village_guard"]`} {
		if !strings.Contains(body, want) {
			t.Fatalf("expected response body to contain %s, got %s", want, body)
		}
	}
	if got := rec.Header().Get("Content-Type"); !strings.HasPrefix(got, "application/json") {
		t.Fatalf("expected JSON content type, got %q", got)
	}
}

func TestLocalInteractionStoreCrashTempCleanupEndpointRejectsNonLoopbackRemoteAddr(t *testing.T) {
	cleaner := &stubInteractionStoreCrashTempCleaner{summary: map[string]any{"definition_count": 1}}
	mux := RegisterLocalInteractionStoreCrashTempCleanupEndpoint(NewPprofMux("gamed"), cleaner.Cleanup)

	req := httptest.NewRequest(http.MethodPost, "/local/interaction-store/crash-temps/cleanup", nil)
	req.RemoteAddr = "203.0.113.10:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected status %d, got %d", http.StatusForbidden, rec.Code)
	}
	if cleaner.calls != 0 {
		t.Fatalf("expected cleaner not to be called, got %d", cleaner.calls)
	}
}

func TestLocalInteractionStoreCrashTempCleanupEndpointRejectsWrongMethod(t *testing.T) {
	cleaner := &stubInteractionStoreCrashTempCleaner{summary: map[string]any{"definition_count": 1}}
	mux := RegisterLocalInteractionStoreCrashTempCleanupEndpoint(NewPprofMux("gamed"), cleaner.Cleanup)

	req := httptest.NewRequest(http.MethodGet, "/local/interaction-store/crash-temps/cleanup", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected status %d, got %d", http.StatusMethodNotAllowed, rec.Code)
	}
	if cleaner.calls != 0 {
		t.Fatalf("expected cleaner not to be called, got %d", cleaner.calls)
	}
}

func TestLocalInteractionStoreCrashTempCleanupEndpointRejectsUnexpectedBody(t *testing.T) {
	cleaner := &stubInteractionStoreCrashTempCleaner{summary: map[string]any{"definition_count": 1}}
	mux := RegisterLocalInteractionStoreCrashTempCleanupEndpoint(NewPprofMux("gamed"), cleaner.Cleanup)

	req := httptest.NewRequest(http.MethodPost, "/local/interaction-store/crash-temps/cleanup", strings.NewReader(`{"confirm":true}`))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected status %d, got %d", http.StatusBadRequest, rec.Code)
	}
	if cleaner.calls != 0 {
		t.Fatalf("expected cleaner not to be called, got %d", cleaner.calls)
	}
}

func TestLocalInteractionStoreCrashTempCleanupEndpointRejectsOversizedBody(t *testing.T) {
	cleaner := &stubInteractionStoreCrashTempCleaner{summary: map[string]any{"definition_count": 1}}
	mux := RegisterLocalInteractionStoreCrashTempCleanupEndpoint(NewPprofMux("gamed"), cleaner.Cleanup)

	req := httptest.NewRequest(http.MethodPost, "/local/interaction-store/crash-temps/cleanup", strings.NewReader(strings.Repeat(" ", maxLocalAccountStoreMutationBodyBytes+1)))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("expected status %d, got %d", http.StatusRequestEntityTooLarge, rec.Code)
	}
	if cleaner.calls != 0 {
		t.Fatalf("expected cleaner not to be called, got %d", cleaner.calls)
	}
}

func TestLocalInteractionStoreCrashTempCleanupEndpointReportsCleanupFailure(t *testing.T) {
	cleaner := &stubInteractionStoreCrashTempCleaner{err: errStubInteractionStoreInvalid}
	mux := RegisterLocalInteractionStoreCrashTempCleanupEndpoint(NewPprofMux("gamed"), cleaner.Cleanup)

	req := httptest.NewRequest(http.MethodPost, "/local/interaction-store/crash-temps/cleanup", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusConflict {
		t.Fatalf("expected status %d, got %d", http.StatusConflict, rec.Code)
	}
	if cleaner.calls != 1 {
		t.Fatalf("expected cleaner to be called once, got %d", cleaner.calls)
	}
}

func TestLocalItemTemplateStoreBackupEndpointBacksUpToLoopbackRequestedDirectory(t *testing.T) {
	backer := &stubItemTemplateStoreBacker{summary: map[string]any{"template_count": 2, "vnums": []uint32{11200, 27001}}}
	mux := RegisterLocalItemTemplateStoreBackupEndpoint(NewPprofMux("gamed"), backer.Backup)

	req := httptest.NewRequest(http.MethodPost, "/local/item-templates/backup", strings.NewReader(`{"dst_dir":"/tmp/item-template-backup"}`))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, rec.Code)
	}
	if backer.calls != 1 || backer.dstDir != "/tmp/item-template-backup" {
		t.Fatalf("expected backup callback once with requested dst dir, calls=%d dst=%q", backer.calls, backer.dstDir)
	}
	body := rec.Body.String()
	for _, want := range []string{`"template_count":2`, `"vnums":[11200,27001]`} {
		if !strings.Contains(body, want) {
			t.Fatalf("expected response body to contain %s, got %s", want, body)
		}
	}
	if got := rec.Header().Get("Content-Type"); !strings.HasPrefix(got, "application/json") {
		t.Fatalf("expected JSON content type, got %q", got)
	}
}

func TestLocalItemTemplateStoreBackupEndpointRejectsNonLoopbackRemoteAddr(t *testing.T) {
	backer := &stubItemTemplateStoreBacker{summary: map[string]any{"template_count": 1}}
	mux := RegisterLocalItemTemplateStoreBackupEndpoint(NewPprofMux("gamed"), backer.Backup)

	req := httptest.NewRequest(http.MethodPost, "/local/item-templates/backup", strings.NewReader(`{"dst_dir":"/tmp/item-template-backup"}`))
	req.RemoteAddr = "203.0.113.10:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected status %d, got %d", http.StatusForbidden, rec.Code)
	}
	if backer.calls != 0 {
		t.Fatalf("expected backup callback not to be called, got %d", backer.calls)
	}
}

func TestLocalItemTemplateStoreBackupEndpointRejectsInvalidBody(t *testing.T) {
	backer := &stubItemTemplateStoreBacker{summary: map[string]any{"template_count": 1}}
	mux := RegisterLocalItemTemplateStoreBackupEndpoint(NewPprofMux("gamed"), backer.Backup)

	for _, body := range []string{``, `{"dst_dir":"   "}`, `{"dst_dir":"/tmp/item-template-backup","extra":true}`, `{"dst_dir":"/tmp/item-template-backup"} {}`} {
		t.Run(body, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/local/item-templates/backup", strings.NewReader(body))
			req.RemoteAddr = "127.0.0.1:12345"
			rec := httptest.NewRecorder()

			mux.ServeHTTP(rec, req)

			if rec.Code != http.StatusBadRequest {
				t.Fatalf("expected status %d, got %d", http.StatusBadRequest, rec.Code)
			}
		})
	}
	if backer.calls != 0 {
		t.Fatalf("expected backup callback not to be called, got %d", backer.calls)
	}
}

func TestLocalItemTemplateStoreBackupEndpointReportsBackupFailure(t *testing.T) {
	backer := &stubItemTemplateStoreBacker{err: errStubItemTemplateStoreInvalid}
	mux := RegisterLocalItemTemplateStoreBackupEndpoint(NewPprofMux("gamed"), backer.Backup)

	req := httptest.NewRequest(http.MethodPost, "/local/item-templates/backup", strings.NewReader(`{"dst_dir":"/tmp/item-template-backup"}`))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusConflict {
		t.Fatalf("expected status %d, got %d", http.StatusConflict, rec.Code)
	}
	if backer.calls != 1 {
		t.Fatalf("expected backup callback to be called once, got %d", backer.calls)
	}
}

func TestLocalItemTemplateStoreBackupEndpointRejectsWrongMethod(t *testing.T) {
	backer := &stubItemTemplateStoreBacker{summary: map[string]any{"template_count": 1}}
	mux := RegisterLocalItemTemplateStoreBackupEndpoint(NewPprofMux("gamed"), backer.Backup)

	req := httptest.NewRequest(http.MethodGet, "/local/item-templates/backup", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected status %d, got %d", http.StatusMethodNotAllowed, rec.Code)
	}
	if backer.calls != 0 {
		t.Fatalf("expected backup callback not to be called, got %d", backer.calls)
	}
}

func TestLocalItemTemplateStoreBackupValidateEndpointDryRunsLoopbackRequestedSource(t *testing.T) {
	validator := &stubItemTemplateStoreBackupValidator{summary: map[string]any{"template_count": 2, "vnums": []uint32{11200, 27001}, "crash_temp_count": 1, "crash_temp_files": []string{".item-templates-crashed.json"}}}
	mux := RegisterLocalItemTemplateStoreBackupValidateEndpoint(NewPprofMux("gamed"), validator.ValidateBackup)

	req := httptest.NewRequest(http.MethodPost, "/local/item-templates/backup/validate", strings.NewReader(`{"src_dir":"/tmp/item-template-backup"}`))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, rec.Code)
	}
	if validator.calls != 1 || validator.srcDir != "/tmp/item-template-backup" {
		t.Fatalf("expected validate callback once with requested src dir, calls=%d src=%q", validator.calls, validator.srcDir)
	}
	body := rec.Body.String()
	for _, want := range []string{`"template_count":2`, `"vnums":[11200,27001]`, `"crash_temp_count":1`, `"crash_temp_files":[".item-templates-crashed.json"]`} {
		if !strings.Contains(body, want) {
			t.Fatalf("expected response body to contain %s, got %s", want, body)
		}
	}
}

func TestLocalItemTemplateStoreBackupValidateEndpointRejectsNonLoopbackRemoteAddr(t *testing.T) {
	validator := &stubItemTemplateStoreBackupValidator{summary: map[string]any{"template_count": 1}}
	mux := RegisterLocalItemTemplateStoreBackupValidateEndpoint(NewPprofMux("gamed"), validator.ValidateBackup)

	req := httptest.NewRequest(http.MethodPost, "/local/item-templates/backup/validate", strings.NewReader(`{"src_dir":"/tmp/item-template-backup"}`))
	req.RemoteAddr = "203.0.113.10:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected status %d, got %d", http.StatusForbidden, rec.Code)
	}
	if validator.calls != 0 {
		t.Fatalf("expected validate callback not to be called, got %d", validator.calls)
	}
}

func TestLocalItemTemplateStoreBackupValidateEndpointRejectsInvalidBody(t *testing.T) {
	validator := &stubItemTemplateStoreBackupValidator{summary: map[string]any{"template_count": 1}}
	mux := RegisterLocalItemTemplateStoreBackupValidateEndpoint(NewPprofMux("gamed"), validator.ValidateBackup)

	for _, body := range []string{``, `{"src_dir":"   "}`, `{"src_dir":"/tmp/item-template-backup","extra":true}`, `{"src_dir":"/tmp/item-template-backup"} {}`} {
		t.Run(body, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/local/item-templates/backup/validate", strings.NewReader(body))
			req.RemoteAddr = "127.0.0.1:12345"
			rec := httptest.NewRecorder()

			mux.ServeHTTP(rec, req)

			if rec.Code != http.StatusBadRequest {
				t.Fatalf("expected status %d, got %d", http.StatusBadRequest, rec.Code)
			}
		})
	}
	if validator.calls != 0 {
		t.Fatalf("expected validate callback not to be called, got %d", validator.calls)
	}
}

func TestLocalItemTemplateStoreBackupValidateEndpointReportsValidationFailure(t *testing.T) {
	validator := &stubItemTemplateStoreBackupValidator{err: errStubItemTemplateStoreInvalid}
	mux := RegisterLocalItemTemplateStoreBackupValidateEndpoint(NewPprofMux("gamed"), validator.ValidateBackup)

	req := httptest.NewRequest(http.MethodPost, "/local/item-templates/backup/validate", strings.NewReader(`{"src_dir":"/tmp/item-template-backup"}`))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusConflict {
		t.Fatalf("expected status %d, got %d", http.StatusConflict, rec.Code)
	}
	if validator.calls != 1 {
		t.Fatalf("expected validate callback to be called once, got %d", validator.calls)
	}
}

func TestLocalItemTemplateStoreBackupValidateEndpointRejectsWrongMethod(t *testing.T) {
	validator := &stubItemTemplateStoreBackupValidator{summary: map[string]any{"template_count": 1}}
	mux := RegisterLocalItemTemplateStoreBackupValidateEndpoint(NewPprofMux("gamed"), validator.ValidateBackup)

	req := httptest.NewRequest(http.MethodGet, "/local/item-templates/backup/validate", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected status %d, got %d", http.StatusMethodNotAllowed, rec.Code)
	}
	if validator.calls != 0 {
		t.Fatalf("expected validate callback not to be called, got %d", validator.calls)
	}
}

func TestLocalItemTemplateStoreRestoreEndpointRestoresFromLoopbackRequestedSource(t *testing.T) {
	restorer := &stubItemTemplateStoreRestorer{summary: map[string]any{"template_count": 2, "vnums": []uint32{11200, 27001}}}
	mux := RegisterLocalItemTemplateStoreRestoreEndpoint(NewPprofMux("gamed"), restorer.Restore)

	req := httptest.NewRequest(http.MethodPost, "/local/item-templates/restore", strings.NewReader(`{"src_dir":"/tmp/item-template-backup"}`))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, rec.Code)
	}
	if restorer.calls != 1 || restorer.srcDir != "/tmp/item-template-backup" {
		t.Fatalf("expected restore callback once with requested src dir, calls=%d src=%q", restorer.calls, restorer.srcDir)
	}
	body := rec.Body.String()
	for _, want := range []string{`"template_count":2`, `"vnums":[11200,27001]`} {
		if !strings.Contains(body, want) {
			t.Fatalf("expected response body to contain %s, got %s", want, body)
		}
	}
	if got := rec.Header().Get("Content-Type"); !strings.HasPrefix(got, "application/json") {
		t.Fatalf("expected JSON content type, got %q", got)
	}
}

func TestLocalItemTemplateStoreRestoreEndpointRejectsNonLoopbackRemoteAddr(t *testing.T) {
	restorer := &stubItemTemplateStoreRestorer{summary: map[string]any{"template_count": 1}}
	mux := RegisterLocalItemTemplateStoreRestoreEndpoint(NewPprofMux("gamed"), restorer.Restore)

	req := httptest.NewRequest(http.MethodPost, "/local/item-templates/restore", strings.NewReader(`{"src_dir":"/tmp/item-template-backup"}`))
	req.RemoteAddr = "203.0.113.10:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected status %d, got %d", http.StatusForbidden, rec.Code)
	}
	if restorer.calls != 0 {
		t.Fatalf("expected restore callback not to be called, got %d", restorer.calls)
	}
}

func TestLocalItemTemplateStoreRestoreEndpointRejectsInvalidBody(t *testing.T) {
	restorer := &stubItemTemplateStoreRestorer{summary: map[string]any{"template_count": 1}}
	mux := RegisterLocalItemTemplateStoreRestoreEndpoint(NewPprofMux("gamed"), restorer.Restore)

	for _, body := range []string{``, `{"src_dir":"   "}`, `{"src_dir":"/tmp/item-template-backup","extra":true}`, `{"src_dir":"/tmp/item-template-backup"} {}`} {
		t.Run(body, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/local/item-templates/restore", strings.NewReader(body))
			req.RemoteAddr = "127.0.0.1:12345"
			rec := httptest.NewRecorder()

			mux.ServeHTTP(rec, req)

			if rec.Code != http.StatusBadRequest {
				t.Fatalf("expected status %d, got %d", http.StatusBadRequest, rec.Code)
			}
		})
	}
	if restorer.calls != 0 {
		t.Fatalf("expected restore callback not to be called, got %d", restorer.calls)
	}
}

func TestLocalItemTemplateStoreRestoreEndpointRejectsOversizedBody(t *testing.T) {
	restorer := &stubItemTemplateStoreRestorer{summary: map[string]any{"template_count": 1}}
	mux := RegisterLocalItemTemplateStoreRestoreEndpoint(NewPprofMux("gamed"), restorer.Restore)
	body := `{"src_dir":"` + strings.Repeat("a", maxLocalAccountStoreMutationBodyBytes+1) + `"}`

	req := httptest.NewRequest(http.MethodPost, "/local/item-templates/restore", strings.NewReader(body))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("expected status %d, got %d", http.StatusRequestEntityTooLarge, rec.Code)
	}
	if restorer.calls != 0 {
		t.Fatalf("expected restore callback not to be called, got %d", restorer.calls)
	}
}

func TestLocalItemTemplateStoreRestoreEndpointReportsRestoreFailure(t *testing.T) {
	restorer := &stubItemTemplateStoreRestorer{err: errStubItemTemplateStoreInvalid}
	mux := RegisterLocalItemTemplateStoreRestoreEndpoint(NewPprofMux("gamed"), restorer.Restore)

	req := httptest.NewRequest(http.MethodPost, "/local/item-templates/restore", strings.NewReader(`{"src_dir":"/tmp/item-template-backup"}`))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusConflict {
		t.Fatalf("expected status %d, got %d", http.StatusConflict, rec.Code)
	}
	if restorer.calls != 1 {
		t.Fatalf("expected restore callback to be called once, got %d", restorer.calls)
	}
}

func TestLocalItemTemplateStoreRestoreEndpointRejectsWrongMethod(t *testing.T) {
	restorer := &stubItemTemplateStoreRestorer{summary: map[string]any{"template_count": 1}}
	mux := RegisterLocalItemTemplateStoreRestoreEndpoint(NewPprofMux("gamed"), restorer.Restore)

	req := httptest.NewRequest(http.MethodGet, "/local/item-templates/restore", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected status %d, got %d", http.StatusMethodNotAllowed, rec.Code)
	}
	if restorer.calls != 0 {
		t.Fatalf("expected restore callback not to be called, got %d", restorer.calls)
	}
}

func TestLocalCubeRecipeStoreBackupEndpointBacksUpToLoopbackRequestedDirectory(t *testing.T) {
	backer := &stubCubeRecipeStoreBacker{summary: map[string]any{"npc_count": 1, "recipe_count": 2, "npc_vnums": []uint32{20022}}}
	mux := RegisterLocalCubeRecipeStoreBackupEndpoint(NewPprofMux("gamed"), backer.Backup)

	req := httptest.NewRequest(http.MethodPost, "/local/cube-recipe-store/backup", strings.NewReader(`{"dst_dir":"/tmp/cube-recipe-backup"}`))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, rec.Code)
	}
	if backer.calls != 1 || backer.dstDir != "/tmp/cube-recipe-backup" {
		t.Fatalf("expected backup callback once with requested dst dir, calls=%d dst=%q", backer.calls, backer.dstDir)
	}
	body := rec.Body.String()
	for _, want := range []string{`"npc_count":1`, `"recipe_count":2`, `"npc_vnums":[20022]`} {
		if !strings.Contains(body, want) {
			t.Fatalf("expected response body to contain %s, got %s", want, body)
		}
	}
	if got := rec.Header().Get("Content-Type"); !strings.HasPrefix(got, "application/json") {
		t.Fatalf("expected JSON content type, got %q", got)
	}
}

func TestLocalCubeRecipeStoreBackupEndpointRejectsNonLoopbackRemoteAddr(t *testing.T) {
	backer := &stubCubeRecipeStoreBacker{summary: map[string]any{"npc_count": 1}}
	mux := RegisterLocalCubeRecipeStoreBackupEndpoint(NewPprofMux("gamed"), backer.Backup)

	req := httptest.NewRequest(http.MethodPost, "/local/cube-recipe-store/backup", strings.NewReader(`{"dst_dir":"/tmp/cube-recipe-backup"}`))
	req.RemoteAddr = "203.0.113.10:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected status %d, got %d", http.StatusForbidden, rec.Code)
	}
	if backer.calls != 0 {
		t.Fatalf("expected backup callback not to be called, got %d", backer.calls)
	}
}

func TestLocalCubeRecipeStoreBackupEndpointRejectsInvalidBody(t *testing.T) {
	backer := &stubCubeRecipeStoreBacker{summary: map[string]any{"npc_count": 1}}
	mux := RegisterLocalCubeRecipeStoreBackupEndpoint(NewPprofMux("gamed"), backer.Backup)

	for _, body := range []string{``, `{"dst_dir":"   "}`, `{"dst_dir":"/tmp/cube-recipe-backup","extra":true}`, `{"dst_dir":"/tmp/cube-recipe-backup"} {}`} {
		t.Run(body, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/local/cube-recipe-store/backup", strings.NewReader(body))
			req.RemoteAddr = "127.0.0.1:12345"
			rec := httptest.NewRecorder()

			mux.ServeHTTP(rec, req)

			if rec.Code != http.StatusBadRequest {
				t.Fatalf("expected status %d, got %d", http.StatusBadRequest, rec.Code)
			}
		})
	}
	if backer.calls != 0 {
		t.Fatalf("expected backup callback not to be called, got %d", backer.calls)
	}
}

func TestLocalCubeRecipeStoreBackupEndpointReportsBackupFailure(t *testing.T) {
	backer := &stubCubeRecipeStoreBacker{err: errStubCubeRecipeStoreInvalid}
	mux := RegisterLocalCubeRecipeStoreBackupEndpoint(NewPprofMux("gamed"), backer.Backup)

	req := httptest.NewRequest(http.MethodPost, "/local/cube-recipe-store/backup", strings.NewReader(`{"dst_dir":"/tmp/cube-recipe-backup"}`))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusConflict {
		t.Fatalf("expected status %d, got %d", http.StatusConflict, rec.Code)
	}
	if backer.calls != 1 {
		t.Fatalf("expected backup callback to be called once, got %d", backer.calls)
	}
}

func TestLocalCubeRecipeStoreBackupEndpointRejectsWrongMethod(t *testing.T) {
	backer := &stubCubeRecipeStoreBacker{summary: map[string]any{"npc_count": 1}}
	mux := RegisterLocalCubeRecipeStoreBackupEndpoint(NewPprofMux("gamed"), backer.Backup)

	req := httptest.NewRequest(http.MethodGet, "/local/cube-recipe-store/backup", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected status %d, got %d", http.StatusMethodNotAllowed, rec.Code)
	}
	if backer.calls != 0 {
		t.Fatalf("expected backup callback not to be called, got %d", backer.calls)
	}
}

func TestLocalCubeRecipeStoreBackupValidateEndpointDryRunsLoopbackRequestedSource(t *testing.T) {
	validator := &stubCubeRecipeStoreBackupValidator{summary: map[string]any{"npc_count": 1, "recipe_count": 2, "npc_vnums": []uint32{20022}, "crash_temp_count": 1, "crash_temp_files": []string{".cube-recipes-crashed.json"}}}
	mux := RegisterLocalCubeRecipeStoreBackupValidateEndpoint(NewPprofMux("gamed"), validator.ValidateBackup)

	req := httptest.NewRequest(http.MethodPost, "/local/cube-recipe-store/backup/validate", strings.NewReader(`{"src_dir":"/tmp/cube-recipe-backup"}`))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, rec.Code)
	}
	if validator.calls != 1 || validator.srcDir != "/tmp/cube-recipe-backup" {
		t.Fatalf("expected validate callback once with requested src dir, calls=%d src=%q", validator.calls, validator.srcDir)
	}
	body := rec.Body.String()
	for _, want := range []string{`"npc_count":1`, `"recipe_count":2`, `"npc_vnums":[20022]`, `"crash_temp_count":1`, `"crash_temp_files":[".cube-recipes-crashed.json"]`} {
		if !strings.Contains(body, want) {
			t.Fatalf("expected response body to contain %s, got %s", want, body)
		}
	}
}

func TestLocalCubeRecipeStoreBackupValidateEndpointRejectsNonLoopbackRemoteAddr(t *testing.T) {
	validator := &stubCubeRecipeStoreBackupValidator{summary: map[string]any{"npc_count": 1}}
	mux := RegisterLocalCubeRecipeStoreBackupValidateEndpoint(NewPprofMux("gamed"), validator.ValidateBackup)

	req := httptest.NewRequest(http.MethodPost, "/local/cube-recipe-store/backup/validate", strings.NewReader(`{"src_dir":"/tmp/cube-recipe-backup"}`))
	req.RemoteAddr = "203.0.113.10:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected status %d, got %d", http.StatusForbidden, rec.Code)
	}
	if validator.calls != 0 {
		t.Fatalf("expected validate callback not to be called, got %d", validator.calls)
	}
}

func TestLocalCubeRecipeStoreBackupValidateEndpointRejectsInvalidBody(t *testing.T) {
	validator := &stubCubeRecipeStoreBackupValidator{summary: map[string]any{"npc_count": 1}}
	mux := RegisterLocalCubeRecipeStoreBackupValidateEndpoint(NewPprofMux("gamed"), validator.ValidateBackup)

	for _, body := range []string{``, `{"src_dir":"   "}`, `{"src_dir":"/tmp/cube-recipe-backup","extra":true}`, `{"src_dir":"/tmp/cube-recipe-backup"} {}`} {
		t.Run(body, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/local/cube-recipe-store/backup/validate", strings.NewReader(body))
			req.RemoteAddr = "127.0.0.1:12345"
			rec := httptest.NewRecorder()

			mux.ServeHTTP(rec, req)

			if rec.Code != http.StatusBadRequest {
				t.Fatalf("expected status %d, got %d", http.StatusBadRequest, rec.Code)
			}
		})
	}
	if validator.calls != 0 {
		t.Fatalf("expected validate callback not to be called, got %d", validator.calls)
	}
}

func TestLocalCubeRecipeStoreBackupValidateEndpointReportsValidationFailure(t *testing.T) {
	validator := &stubCubeRecipeStoreBackupValidator{err: errStubCubeRecipeStoreInvalid}
	mux := RegisterLocalCubeRecipeStoreBackupValidateEndpoint(NewPprofMux("gamed"), validator.ValidateBackup)

	req := httptest.NewRequest(http.MethodPost, "/local/cube-recipe-store/backup/validate", strings.NewReader(`{"src_dir":"/tmp/cube-recipe-backup"}`))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusConflict {
		t.Fatalf("expected status %d, got %d", http.StatusConflict, rec.Code)
	}
	if validator.calls != 1 {
		t.Fatalf("expected validate callback to be called once, got %d", validator.calls)
	}
}

func TestLocalCubeRecipeStoreBackupValidateEndpointRejectsWrongMethod(t *testing.T) {
	validator := &stubCubeRecipeStoreBackupValidator{summary: map[string]any{"npc_count": 1}}
	mux := RegisterLocalCubeRecipeStoreBackupValidateEndpoint(NewPprofMux("gamed"), validator.ValidateBackup)

	req := httptest.NewRequest(http.MethodGet, "/local/cube-recipe-store/backup/validate", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected status %d, got %d", http.StatusMethodNotAllowed, rec.Code)
	}
	if validator.calls != 0 {
		t.Fatalf("expected validate callback not to be called, got %d", validator.calls)
	}
}

func TestLocalCubeRecipeStoreRestoreEndpointRestoresFromLoopbackRequestedSource(t *testing.T) {
	restorer := &stubCubeRecipeStoreRestorer{summary: map[string]any{"npc_count": 1, "recipe_count": 2, "npc_vnums": []uint32{20022}}}
	mux := RegisterLocalCubeRecipeStoreRestoreEndpoint(NewPprofMux("gamed"), restorer.Restore)

	req := httptest.NewRequest(http.MethodPost, "/local/cube-recipe-store/restore", strings.NewReader(`{"src_dir":"/tmp/cube-recipe-backup"}`))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, rec.Code)
	}
	if restorer.calls != 1 || restorer.srcDir != "/tmp/cube-recipe-backup" {
		t.Fatalf("expected restore callback once with requested src dir, calls=%d src=%q", restorer.calls, restorer.srcDir)
	}
	body := rec.Body.String()
	for _, want := range []string{`"npc_count":1`, `"recipe_count":2`, `"npc_vnums":[20022]`} {
		if !strings.Contains(body, want) {
			t.Fatalf("expected response body to contain %s, got %s", want, body)
		}
	}
	if got := rec.Header().Get("Content-Type"); !strings.HasPrefix(got, "application/json") {
		t.Fatalf("expected JSON content type, got %q", got)
	}
}

func TestLocalCubeRecipeStoreRestoreEndpointRejectsNonLoopbackRemoteAddr(t *testing.T) {
	restorer := &stubCubeRecipeStoreRestorer{summary: map[string]any{"npc_count": 1}}
	mux := RegisterLocalCubeRecipeStoreRestoreEndpoint(NewPprofMux("gamed"), restorer.Restore)

	req := httptest.NewRequest(http.MethodPost, "/local/cube-recipe-store/restore", strings.NewReader(`{"src_dir":"/tmp/cube-recipe-backup"}`))
	req.RemoteAddr = "203.0.113.10:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected status %d, got %d", http.StatusForbidden, rec.Code)
	}
	if restorer.calls != 0 {
		t.Fatalf("expected restore callback not to be called, got %d", restorer.calls)
	}
}

func TestLocalCubeRecipeStoreRestoreEndpointRejectsInvalidBody(t *testing.T) {
	restorer := &stubCubeRecipeStoreRestorer{summary: map[string]any{"npc_count": 1}}
	mux := RegisterLocalCubeRecipeStoreRestoreEndpoint(NewPprofMux("gamed"), restorer.Restore)

	for _, body := range []string{``, `{"src_dir":"   "}`, `{"src_dir":"/tmp/cube-recipe-backup","extra":true}`, `{"src_dir":"/tmp/cube-recipe-backup"} {}`} {
		t.Run(body, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/local/cube-recipe-store/restore", strings.NewReader(body))
			req.RemoteAddr = "127.0.0.1:12345"
			rec := httptest.NewRecorder()

			mux.ServeHTTP(rec, req)

			if rec.Code != http.StatusBadRequest {
				t.Fatalf("expected status %d, got %d", http.StatusBadRequest, rec.Code)
			}
		})
	}
	if restorer.calls != 0 {
		t.Fatalf("expected restore callback not to be called, got %d", restorer.calls)
	}
}

func TestLocalCubeRecipeStoreRestoreEndpointRejectsOversizedBody(t *testing.T) {
	restorer := &stubCubeRecipeStoreRestorer{summary: map[string]any{"npc_count": 1}}
	mux := RegisterLocalCubeRecipeStoreRestoreEndpoint(NewPprofMux("gamed"), restorer.Restore)
	body := `{"src_dir":"` + strings.Repeat("a", maxLocalAccountStoreMutationBodyBytes+1) + `"}`

	req := httptest.NewRequest(http.MethodPost, "/local/cube-recipe-store/restore", strings.NewReader(body))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("expected status %d, got %d", http.StatusRequestEntityTooLarge, rec.Code)
	}
	if restorer.calls != 0 {
		t.Fatalf("expected restore callback not to be called, got %d", restorer.calls)
	}
}

func TestLocalCubeRecipeStoreRestoreEndpointReportsRestoreFailure(t *testing.T) {
	restorer := &stubCubeRecipeStoreRestorer{err: errStubCubeRecipeStoreInvalid}
	mux := RegisterLocalCubeRecipeStoreRestoreEndpoint(NewPprofMux("gamed"), restorer.Restore)

	req := httptest.NewRequest(http.MethodPost, "/local/cube-recipe-store/restore", strings.NewReader(`{"src_dir":"/tmp/cube-recipe-backup"}`))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusConflict {
		t.Fatalf("expected status %d, got %d", http.StatusConflict, rec.Code)
	}
	if restorer.calls != 1 {
		t.Fatalf("expected restore callback to be called once, got %d", restorer.calls)
	}
}

func TestLocalCubeRecipeStoreRestoreEndpointRejectsWrongMethod(t *testing.T) {
	restorer := &stubCubeRecipeStoreRestorer{summary: map[string]any{"npc_count": 1}}
	mux := RegisterLocalCubeRecipeStoreRestoreEndpoint(NewPprofMux("gamed"), restorer.Restore)

	req := httptest.NewRequest(http.MethodGet, "/local/cube-recipe-store/restore", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected status %d, got %d", http.StatusMethodNotAllowed, rec.Code)
	}
	if restorer.calls != 0 {
		t.Fatalf("expected restore callback not to be called, got %d", restorer.calls)
	}
}

func TestLocalQuestStateStoreBackupEndpointBacksUpToLoopbackRequestedDirectory(t *testing.T) {
	backer := &stubQuestStateStoreBacker{summary: map[string]any{
		"flag_count": 2,
		"characters": []string{"OtherHero", "QuestHero"},
		"quest_refs": []string{"quest:first_steps", "quest:side_quest"},
		"flag_keys":  []string{"OtherHero:quest:side_quest:done", "QuestHero:quest:first_steps:step"},
	}}
	mux := RegisterLocalQuestStateStoreBackupEndpoint(NewPprofMux("gamed"), backer.Backup)

	req := httptest.NewRequest(http.MethodPost, "/local/quest-state/backup", strings.NewReader(`{"dst_dir":"/tmp/quest-state-backup"}`))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, rec.Code)
	}
	if backer.calls != 1 || backer.dstDir != "/tmp/quest-state-backup" {
		t.Fatalf("expected backup callback once with requested dst dir, calls=%d dst=%q", backer.calls, backer.dstDir)
	}
	body := rec.Body.String()
	for _, want := range []string{
		`"flag_count":2`,
		`"characters":["OtherHero","QuestHero"]`,
		`"quest_refs":["quest:first_steps","quest:side_quest"]`,
		`"flag_keys":["OtherHero:quest:side_quest:done","QuestHero:quest:first_steps:step"]`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("expected response body to contain %s, got %s", want, body)
		}
	}
	if got := rec.Header().Get("Content-Type"); !strings.HasPrefix(got, "application/json") {
		t.Fatalf("expected JSON content type, got %q", got)
	}
}

func TestLocalQuestStateStoreBackupEndpointRejectsNonLoopbackRemoteAddr(t *testing.T) {
	backer := &stubQuestStateStoreBacker{summary: map[string]any{"flag_count": 1}}
	mux := RegisterLocalQuestStateStoreBackupEndpoint(NewPprofMux("gamed"), backer.Backup)

	req := httptest.NewRequest(http.MethodPost, "/local/quest-state/backup", strings.NewReader(`{"dst_dir":"/tmp/quest-state-backup"}`))
	req.RemoteAddr = "203.0.113.10:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected status %d, got %d", http.StatusForbidden, rec.Code)
	}
	if backer.calls != 0 {
		t.Fatalf("expected backup callback not to be called, got %d", backer.calls)
	}
}

func TestLocalQuestStateStoreBackupValidateEndpointDryRunsLoopbackRequestedSource(t *testing.T) {
	validator := &stubQuestStateStoreBackupValidator{summary: map[string]any{
		"flag_count": 2,
		"characters": []string{"OtherHero", "QuestHero"},
		"quest_refs": []string{"quest:first_steps", "quest:side_quest"},
		"flag_keys":  []string{"OtherHero:quest:side_quest:done", "QuestHero:quest:first_steps:step"},
	}}
	mux := RegisterLocalQuestStateStoreBackupValidateEndpoint(NewPprofMux("gamed"), validator.ValidateBackup)

	req := httptest.NewRequest(http.MethodPost, "/local/quest-state/backup/validate", strings.NewReader(`{"src_dir":"/tmp/quest-state-backup"}`))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, rec.Code)
	}
	if validator.calls != 1 || validator.srcDir != "/tmp/quest-state-backup" {
		t.Fatalf("expected validate callback once with requested src dir, calls=%d src=%q", validator.calls, validator.srcDir)
	}
	body := rec.Body.String()
	for _, want := range []string{
		`"flag_count":2`,
		`"characters":["OtherHero","QuestHero"]`,
		`"quest_refs":["quest:first_steps","quest:side_quest"]`,
		`"flag_keys":["OtherHero:quest:side_quest:done","QuestHero:quest:first_steps:step"]`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("expected response body to contain %s, got %s", want, body)
		}
	}
}

func TestLocalQuestStateStoreRestoreEndpointRestoresFromLoopbackRequestedSource(t *testing.T) {
	restorer := &stubQuestStateStoreRestorer{summary: map[string]any{
		"flag_count": 2,
		"characters": []string{"OtherHero", "QuestHero"},
		"quest_refs": []string{"quest:first_steps", "quest:side_quest"},
		"flag_keys":  []string{"OtherHero:quest:side_quest:done", "QuestHero:quest:first_steps:step"},
	}}
	mux := RegisterLocalQuestStateStoreRestoreEndpoint(NewPprofMux("gamed"), restorer.Restore)

	req := httptest.NewRequest(http.MethodPost, "/local/quest-state/restore", strings.NewReader(`{"src_dir":"/tmp/quest-state-backup"}`))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, rec.Code)
	}
	if restorer.calls != 1 || restorer.srcDir != "/tmp/quest-state-backup" {
		t.Fatalf("expected restore callback once with requested src dir, calls=%d src=%q", restorer.calls, restorer.srcDir)
	}
	body := rec.Body.String()
	for _, want := range []string{
		`"flag_count":2`,
		`"characters":["OtherHero","QuestHero"]`,
		`"quest_refs":["quest:first_steps","quest:side_quest"]`,
		`"flag_keys":["OtherHero:quest:side_quest:done","QuestHero:quest:first_steps:step"]`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("expected response body to contain %s, got %s", want, body)
		}
	}
	if got := rec.Header().Get("Content-Type"); !strings.HasPrefix(got, "application/json") {
		t.Fatalf("expected JSON content type, got %q", got)
	}
}

func TestLocalInteractionStoreBackupEndpointBacksUpToLoopbackRequestedDirectory(t *testing.T) {
	backer := &stubInteractionStoreBacker{summary: map[string]any{
		"definition_count": 2,
		"definition_keys":  []string{"info:lore:alchemist", "talk:npc:village_guard"},
	}}
	mux := RegisterLocalInteractionStoreBackupEndpoint(NewPprofMux("gamed"), backer.Backup)

	req := httptest.NewRequest(http.MethodPost, "/local/interaction-store/backup", strings.NewReader(`{"dst_dir":"/tmp/interaction-backup"}`))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, rec.Code)
	}
	if backer.calls != 1 || backer.dstDir != "/tmp/interaction-backup" {
		t.Fatalf("expected backup callback once with requested dst dir, calls=%d dst=%q", backer.calls, backer.dstDir)
	}
	body := rec.Body.String()
	for _, want := range []string{
		`"definition_count":2`,
		`"definition_keys":["info:lore:alchemist","talk:npc:village_guard"]`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("expected response body to contain %s, got %s", want, body)
		}
	}
	if got := rec.Header().Get("Content-Type"); !strings.HasPrefix(got, "application/json") {
		t.Fatalf("expected JSON content type, got %q", got)
	}
}

func TestLocalInteractionStoreBackupEndpointRejectsNonLoopbackRemoteAddr(t *testing.T) {
	backer := &stubInteractionStoreBacker{summary: map[string]any{"definition_count": 1}}
	mux := RegisterLocalInteractionStoreBackupEndpoint(NewPprofMux("gamed"), backer.Backup)

	req := httptest.NewRequest(http.MethodPost, "/local/interaction-store/backup", strings.NewReader(`{"dst_dir":"/tmp/interaction-backup"}`))
	req.RemoteAddr = "203.0.113.10:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected status %d, got %d", http.StatusForbidden, rec.Code)
	}
	if backer.calls != 0 {
		t.Fatalf("expected backup callback not to be called, got %d", backer.calls)
	}
}

func TestLocalInteractionStoreBackupValidateEndpointDryRunsLoopbackRequestedSource(t *testing.T) {
	validator := &stubInteractionStoreBackupValidator{summary: map[string]any{
		"definition_count": 2,
		"definition_keys":  []string{"info:lore:alchemist", "talk:npc:village_guard"},
	}}
	mux := RegisterLocalInteractionStoreBackupValidateEndpoint(NewPprofMux("gamed"), validator.ValidateBackup)

	req := httptest.NewRequest(http.MethodPost, "/local/interaction-store/backup/validate", strings.NewReader(`{"src_dir":"/tmp/interaction-backup"}`))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, rec.Code)
	}
	if validator.calls != 1 || validator.srcDir != "/tmp/interaction-backup" {
		t.Fatalf("expected validate callback once with requested src dir, calls=%d src=%q", validator.calls, validator.srcDir)
	}
	body := rec.Body.String()
	for _, want := range []string{
		`"definition_count":2`,
		`"definition_keys":["info:lore:alchemist","talk:npc:village_guard"]`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("expected response body to contain %s, got %s", want, body)
		}
	}
}

func TestLocalInteractionStoreRestoreEndpointRestoresFromLoopbackRequestedSource(t *testing.T) {
	restorer := &stubInteractionStoreRestorer{summary: map[string]any{
		"definition_count": 2,
		"definition_keys":  []string{"info:lore:alchemist", "talk:npc:village_guard"},
	}}
	mux := RegisterLocalInteractionStoreRestoreEndpoint(NewPprofMux("gamed"), restorer.Restore)

	req := httptest.NewRequest(http.MethodPost, "/local/interaction-store/restore", strings.NewReader(`{"src_dir":"/tmp/interaction-backup"}`))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, rec.Code)
	}
	if restorer.calls != 1 || restorer.srcDir != "/tmp/interaction-backup" {
		t.Fatalf("expected restore callback once with requested src dir, calls=%d src=%q", restorer.calls, restorer.srcDir)
	}
	body := rec.Body.String()
	for _, want := range []string{
		`"definition_count":2`,
		`"definition_keys":["info:lore:alchemist","talk:npc:village_guard"]`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("expected response body to contain %s, got %s", want, body)
		}
	}
}

func TestLocalQuestStateStoreRestoreEndpointRejectsNonLoopbackRemoteAddr(t *testing.T) {
	restorer := &stubQuestStateStoreRestorer{summary: map[string]any{"flag_count": 1}}
	mux := RegisterLocalQuestStateStoreRestoreEndpoint(NewPprofMux("gamed"), restorer.Restore)

	req := httptest.NewRequest(http.MethodPost, "/local/quest-state/restore", strings.NewReader(`{"src_dir":"/tmp/quest-state-backup"}`))
	req.RemoteAddr = "203.0.113.10:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected status %d, got %d", http.StatusForbidden, rec.Code)
	}
	if restorer.calls != 0 {
		t.Fatalf("expected restore callback not to be called, got %d", restorer.calls)
	}
}

func TestLocalStaticActorStoreBackupEndpointBacksUpToLoopbackRequestedDirectory(t *testing.T) {
	backer := &stubStaticActorStoreBacker{summary: map[string]any{
		"actor_count":              2,
		"interactable_actor_count": 1,
		"actor_ids":                []uint64{2, 7},
		"actor_names":              []string{"Alchemist", "TrainingDummy"},
	}}
	mux := RegisterLocalStaticActorStoreBackupEndpoint(NewPprofMux("gamed"), backer.Backup)

	req := httptest.NewRequest(http.MethodPost, "/local/static-actors/backup", strings.NewReader(`{"dst_dir":"/tmp/static-actor-backup"}`))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, rec.Code)
	}
	if backer.calls != 1 || backer.dstDir != "/tmp/static-actor-backup" {
		t.Fatalf("expected backup callback once with requested dst dir, calls=%d dst=%q", backer.calls, backer.dstDir)
	}
	body := rec.Body.String()
	for _, want := range []string{
		`"actor_count":2`,
		`"interactable_actor_count":1`,
		`"actor_ids":[2,7]`,
		`"actor_names":["Alchemist","TrainingDummy"]`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("expected response body to contain %s, got %s", want, body)
		}
	}
	if got := rec.Header().Get("Content-Type"); !strings.HasPrefix(got, "application/json") {
		t.Fatalf("expected JSON content type, got %q", got)
	}
}

func TestLocalStaticActorStoreBackupEndpointRejectsNonLoopbackRemoteAddr(t *testing.T) {
	backer := &stubStaticActorStoreBacker{summary: map[string]any{"actor_count": 1}}
	mux := RegisterLocalStaticActorStoreBackupEndpoint(NewPprofMux("gamed"), backer.Backup)

	req := httptest.NewRequest(http.MethodPost, "/local/static-actors/backup", strings.NewReader(`{"dst_dir":"/tmp/static-actor-backup"}`))
	req.RemoteAddr = "203.0.113.10:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected status %d, got %d", http.StatusForbidden, rec.Code)
	}
	if backer.calls != 0 {
		t.Fatalf("expected backup callback not to be called, got %d", backer.calls)
	}
}

func TestLocalStaticActorStoreBackupValidateEndpointDryRunsLoopbackRequestedSource(t *testing.T) {
	validator := &stubStaticActorStoreBackupValidator{summary: map[string]any{
		"actor_count":              2,
		"interactable_actor_count": 1,
		"actor_ids":                []uint64{2, 7},
		"actor_names":              []string{"Alchemist", "TrainingDummy"},
	}}
	mux := RegisterLocalStaticActorStoreBackupValidateEndpoint(NewPprofMux("gamed"), validator.ValidateBackup)

	req := httptest.NewRequest(http.MethodPost, "/local/static-actors/backup/validate", strings.NewReader(`{"src_dir":"/tmp/static-actor-backup"}`))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, rec.Code)
	}
	if validator.calls != 1 || validator.srcDir != "/tmp/static-actor-backup" {
		t.Fatalf("expected validate callback once with requested src dir, calls=%d src=%q", validator.calls, validator.srcDir)
	}
	body := rec.Body.String()
	for _, want := range []string{
		`"actor_count":2`,
		`"interactable_actor_count":1`,
		`"actor_ids":[2,7]`,
		`"actor_names":["Alchemist","TrainingDummy"]`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("expected response body to contain %s, got %s", want, body)
		}
	}
}

func TestLocalStaticActorStoreRestoreEndpointRestoresFromLoopbackRequestedSource(t *testing.T) {
	restorer := &stubStaticActorStoreRestorer{summary: map[string]any{
		"actor_count":              2,
		"interactable_actor_count": 1,
		"actor_ids":                []uint64{2, 7},
		"actor_names":              []string{"Alchemist", "TrainingDummy"},
	}}
	mux := RegisterLocalStaticActorStoreRestoreEndpoint(NewPprofMux("gamed"), restorer.Restore)

	req := httptest.NewRequest(http.MethodPost, "/local/static-actors/restore", strings.NewReader(`{"src_dir":"/tmp/static-actor-backup"}`))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, rec.Code)
	}
	if restorer.calls != 1 || restorer.srcDir != "/tmp/static-actor-backup" {
		t.Fatalf("expected restore callback once with requested src dir, calls=%d src=%q", restorer.calls, restorer.srcDir)
	}
	body := rec.Body.String()
	for _, want := range []string{
		`"actor_count":2`,
		`"interactable_actor_count":1`,
		`"actor_ids":[2,7]`,
		`"actor_names":["Alchemist","TrainingDummy"]`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("expected response body to contain %s, got %s", want, body)
		}
	}
	if got := rec.Header().Get("Content-Type"); !strings.HasPrefix(got, "application/json") {
		t.Fatalf("expected JSON content type, got %q", got)
	}
}

func TestLocalStaticActorStoreRestoreEndpointRejectsNonLoopbackRemoteAddr(t *testing.T) {
	restorer := &stubStaticActorStoreRestorer{summary: map[string]any{"actor_count": 1}}
	mux := RegisterLocalStaticActorStoreRestoreEndpoint(NewPprofMux("gamed"), restorer.Restore)

	req := httptest.NewRequest(http.MethodPost, "/local/static-actors/restore", strings.NewReader(`{"src_dir":"/tmp/static-actor-backup"}`))
	req.RemoteAddr = "203.0.113.10:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected status %d, got %d", http.StatusForbidden, rec.Code)
	}
	if restorer.calls != 0 {
		t.Fatalf("expected restore callback not to be called, got %d", restorer.calls)
	}
}

func TestLocalQuickslotsEndpointReturnsNamedSnapshotForLoopbackGet(t *testing.T) {
	calledName := ""
	mux := RegisterLocalQuickslotsEndpoint(NewPprofMux("gamed"), func(name string) (any, bool) {
		calledName = name
		if name != "MkmkWar" {
			return nil, false
		}
		return map[string]any{
			"name": "MkmkWar",
			"quickslots": []map[string]any{{
				"position": 2,
				"type":     1,
				"slot":     5,
			}},
		}, true
	})

	req := httptest.NewRequest(http.MethodGet, "/local/quickslots/MkmkWar", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, rec.Code)
	}
	if calledName != "MkmkWar" {
		t.Fatalf("expected snapshot callback for MkmkWar, got %q", calledName)
	}
	body := rec.Body.String()
	for _, want := range []string{`"name":"MkmkWar"`, `"quickslots":[{"position":2,"slot":5,"type":1}]`} {
		if !strings.Contains(body, want) {
			t.Fatalf("expected response body to contain %s, got %s", want, body)
		}
	}
	if got := rec.Header().Get("Content-Type"); !strings.HasPrefix(got, "application/json") {
		t.Fatalf("expected JSON content type, got %q", got)
	}
}

func TestLocalQuickslotsEndpointRejectsNonLoopbackAndUnknownNames(t *testing.T) {
	calls := 0
	mux := RegisterLocalQuickslotsEndpoint(NewPprofMux("gamed"), func(name string) (any, bool) {
		calls++
		return nil, false
	})

	nonLoopback := httptest.NewRequest(http.MethodGet, "/local/quickslots/MkmkWar", nil)
	nonLoopback.RemoteAddr = "203.0.113.10:12345"
	nonLoopbackRec := httptest.NewRecorder()
	mux.ServeHTTP(nonLoopbackRec, nonLoopback)
	if nonLoopbackRec.Code != http.StatusForbidden {
		t.Fatalf("expected non-loopback status %d, got %d", http.StatusForbidden, nonLoopbackRec.Code)
	}
	if calls != 0 {
		t.Fatalf("expected callback not to be called for non-loopback request, got %d calls", calls)
	}

	missing := httptest.NewRequest(http.MethodGet, "/local/quickslots/MissingWar", nil)
	missing.RemoteAddr = "127.0.0.1:12345"
	missingRec := httptest.NewRecorder()
	mux.ServeHTTP(missingRec, missing)
	if missingRec.Code != http.StatusNotFound {
		t.Fatalf("expected missing quickslot snapshot status %d, got %d", http.StatusNotFound, missingRec.Code)
	}
	if calls != 1 {
		t.Fatalf("expected callback to be called once for missing loopback request, got %d", calls)
	}
}

type stubAccountStoreValidator struct {
	summary any
	err     error
	calls   int
}

func (s *stubAccountStoreValidator) Validate() (any, error) {
	s.calls++
	return s.summary, s.err
}

var errStubAccountStoreInvalid = errors.New("account store invalid")

type stubAccountStoreCrashTempCleaner struct {
	summary any
	err     error
	calls   int
}

func (s *stubAccountStoreCrashTempCleaner) Cleanup() (any, error) {
	s.calls++
	return s.summary, s.err
}

type stubAccountStoreBacker struct {
	summary any
	err     error
	calls   int
	dstDir  string
}

func (s *stubAccountStoreBacker) Backup(dstDir string) (any, error) {
	s.calls++
	s.dstDir = dstDir
	return s.summary, s.err
}

type stubAccountStoreBackupValidator struct {
	summary any
	err     error
	calls   int
	srcDir  string
}

func (s *stubAccountStoreBackupValidator) ValidateBackup(srcDir string) (any, error) {
	s.calls++
	s.srcDir = srcDir
	return s.summary, s.err
}

type stubAccountStoreRestorer struct {
	summary any
	err     error
	calls   int
	srcDir  string
}

func (s *stubAccountStoreRestorer) Restore(srcDir string) (any, error) {
	s.calls++
	s.srcDir = srcDir
	return s.summary, s.err
}

type stubLoginTicketStoreValidator struct {
	summary any
	err     error
	calls   int
}

func (s *stubLoginTicketStoreValidator) Validate() (any, error) {
	s.calls++
	return s.summary, s.err
}

var errStubLoginTicketStoreInvalid = errors.New("login ticket store invalid")

type stubLoginTicketStoreBacker struct {
	summary any
	err     error
	calls   int
	dstDir  string
}

func (s *stubLoginTicketStoreBacker) Backup(dstDir string) (any, error) {
	s.calls++
	s.dstDir = dstDir
	return s.summary, s.err
}

type stubLoginTicketStoreBackupValidator struct {
	summary any
	err     error
	calls   int
	srcDir  string
}

func (s *stubLoginTicketStoreBackupValidator) ValidateBackup(srcDir string) (any, error) {
	s.calls++
	s.srcDir = srcDir
	return s.summary, s.err
}

type stubLoginTicketStoreRestorer struct {
	summary any
	err     error
	calls   int
	srcDir  string
}

func (s *stubLoginTicketStoreRestorer) Restore(srcDir string) (any, error) {
	s.calls++
	s.srcDir = srcDir
	return s.summary, s.err
}

type stubLoginTicketStoreCrashTempCleaner struct {
	summary any
	err     error
	calls   int
}

func (s *stubLoginTicketStoreCrashTempCleaner) Cleanup() (any, error) {
	s.calls++
	return s.summary, s.err
}

type stubLoginTicketStoreIssuedBeforePreviewer struct {
	summary      any
	err          error
	calls        int
	issuedBefore time.Time
}

func (s *stubLoginTicketStoreIssuedBeforePreviewer) PreviewIssuedBefore(issuedBefore time.Time) (any, error) {
	s.calls++
	s.issuedBefore = issuedBefore
	return s.summary, s.err
}

type stubLoginTicketStoreIssuedBeforeCleaner struct {
	summary      any
	err          error
	calls        int
	issuedBefore time.Time
}

func (s *stubLoginTicketStoreIssuedBeforeCleaner) CleanupIssuedBefore(issuedBefore time.Time) (any, error) {
	s.calls++
	s.issuedBefore = issuedBefore
	return s.summary, s.err
}

type stubItemTemplateStoreValidator struct {
	summary any
	err     error
	calls   int
}

func (s *stubItemTemplateStoreValidator) Validate() (any, error) {
	s.calls++
	return s.summary, s.err
}

var errStubItemTemplateStoreInvalid = errors.New("item template store invalid")

type stubItemTemplateStoreCrashTempCleaner struct {
	summary any
	err     error
	calls   int
}

func (s *stubItemTemplateStoreCrashTempCleaner) Cleanup() (any, error) {
	s.calls++
	return s.summary, s.err
}

type stubStaticActorStoreValidator struct {
	summary any
	err     error
	calls   int
}

func (s *stubStaticActorStoreValidator) Validate() (any, error) {
	s.calls++
	return s.summary, s.err
}

type stubStaticActorStoreCrashTempCleaner struct {
	summary any
	err     error
	calls   int
}

func (s *stubStaticActorStoreCrashTempCleaner) Cleanup() (any, error) {
	s.calls++
	return s.summary, s.err
}

var errStubStaticActorStoreInvalid = errors.New("static actor store invalid")

type stubInteractionStoreValidator struct {
	summary any
	err     error
	calls   int
}

func (s *stubInteractionStoreValidator) Validate() (any, error) {
	s.calls++
	return s.summary, s.err
}

type stubInteractionStoreCrashTempCleaner struct {
	summary any
	err     error
	calls   int
}

func (s *stubInteractionStoreCrashTempCleaner) Cleanup() (any, error) {
	s.calls++
	return s.summary, s.err
}

var errStubInteractionStoreInvalid = errors.New("interaction store invalid")

type stubItemTemplateStoreBacker struct {
	summary any
	err     error
	calls   int
	dstDir  string
}

func (s *stubItemTemplateStoreBacker) Backup(dstDir string) (any, error) {
	s.calls++
	s.dstDir = dstDir
	return s.summary, s.err
}

type stubItemTemplateStoreBackupValidator struct {
	summary any
	err     error
	calls   int
	srcDir  string
}

func (s *stubItemTemplateStoreBackupValidator) ValidateBackup(srcDir string) (any, error) {
	s.calls++
	s.srcDir = srcDir
	return s.summary, s.err
}

type stubItemTemplateStoreRestorer struct {
	summary any
	err     error
	calls   int
	srcDir  string
}

func (s *stubItemTemplateStoreRestorer) Restore(srcDir string) (any, error) {
	s.calls++
	s.srcDir = srcDir
	return s.summary, s.err
}

type stubCubeRecipeStoreBacker struct {
	summary any
	err     error
	calls   int
	dstDir  string
}

func (s *stubCubeRecipeStoreBacker) Backup(dstDir string) (any, error) {
	s.calls++
	s.dstDir = dstDir
	return s.summary, s.err
}

type stubCubeRecipeStoreBackupValidator struct {
	summary any
	err     error
	calls   int
	srcDir  string
}

func (s *stubCubeRecipeStoreBackupValidator) ValidateBackup(srcDir string) (any, error) {
	s.calls++
	s.srcDir = srcDir
	return s.summary, s.err
}

type stubCubeRecipeStoreRestorer struct {
	summary any
	err     error
	calls   int
	srcDir  string
}

func (s *stubCubeRecipeStoreRestorer) Restore(srcDir string) (any, error) {
	s.calls++
	s.srcDir = srcDir
	return s.summary, s.err
}

var errStubCubeRecipeStoreInvalid = errors.New("cube recipe store invalid")

type stubStaticActorStoreBacker struct {
	summary any
	err     error
	calls   int
	dstDir  string
}

func (s *stubStaticActorStoreBacker) Backup(dstDir string) (any, error) {
	s.calls++
	s.dstDir = dstDir
	return s.summary, s.err
}

type stubStaticActorStoreBackupValidator struct {
	summary any
	err     error
	calls   int
	srcDir  string
}

func (s *stubStaticActorStoreBackupValidator) ValidateBackup(srcDir string) (any, error) {
	s.calls++
	s.srcDir = srcDir
	return s.summary, s.err
}

type stubStaticActorStoreRestorer struct {
	summary any
	err     error
	calls   int
	srcDir  string
}

func (s *stubStaticActorStoreRestorer) Restore(srcDir string) (any, error) {
	s.calls++
	s.srcDir = srcDir
	return s.summary, s.err
}

type stubQuestStateStoreBacker struct {
	summary any
	err     error
	calls   int
	dstDir  string
}

func (s *stubQuestStateStoreBacker) Backup(dstDir string) (any, error) {
	s.calls++
	s.dstDir = dstDir
	return s.summary, s.err
}

type stubQuestStateStoreBackupValidator struct {
	summary any
	err     error
	calls   int
	srcDir  string
}

func (s *stubQuestStateStoreBackupValidator) ValidateBackup(srcDir string) (any, error) {
	s.calls++
	s.srcDir = srcDir
	return s.summary, s.err
}

type stubQuestStateStoreRestorer struct {
	summary any
	err     error
	calls   int
	srcDir  string
}

func (s *stubQuestStateStoreRestorer) Restore(srcDir string) (any, error) {
	s.calls++
	s.srcDir = srcDir
	return s.summary, s.err
}

type stubInteractionStoreBacker struct {
	summary any
	err     error
	calls   int
	dstDir  string
}

func (s *stubInteractionStoreBacker) Backup(dstDir string) (any, error) {
	s.calls++
	s.dstDir = dstDir
	return s.summary, s.err
}

type stubInteractionStoreBackupValidator struct {
	summary any
	err     error
	calls   int
	srcDir  string
}

func (s *stubInteractionStoreBackupValidator) ValidateBackup(srcDir string) (any, error) {
	s.calls++
	s.srcDir = srcDir
	return s.summary, s.err
}

type stubInteractionStoreRestorer struct {
	summary any
	err     error
	calls   int
	srcDir  string
}

func (s *stubInteractionStoreRestorer) Restore(srcDir string) (any, error) {
	s.calls++
	s.srcDir = srcDir
	return s.summary, s.err
}

func TestLocalNoticeEndpointQueuesTrimmedLoopbackNotice(t *testing.T) {
	broadcaster := &stubNoticeBroadcaster{delivered: 2}
	mux := NewPprofMuxWithLocalNotice("gamed", broadcaster.BroadcastNotice)

	req := httptest.NewRequest(http.MethodPost, "/local/notice", strings.NewReader("  server maintenance  "))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, rec.Code)
	}
	if broadcaster.calls != 1 || broadcaster.lastMessage != "server maintenance" {
		t.Fatalf("expected broadcaster once with trimmed message, calls=%d message=%q", broadcaster.calls, broadcaster.lastMessage)
	}
	if got := rec.Body.String(); got != "queued 2\n" {
		t.Fatalf("unexpected notice response body %q", got)
	}
	if got := rec.Header().Get("Content-Type"); !strings.HasPrefix(got, "text/plain") {
		t.Fatalf("expected text/plain content type, got %q", got)
	}
}

func TestLocalNoticeEndpointMapScopeIsOptInAndDoesNotChangeGlobalDefault(t *testing.T) {
	global := &stubNoticeBroadcaster{delivered: 3}
	mapCalls := 0
	var mapIndex uint32
	var mapMessage string
	mux := NewPprofMuxWithLocalRuntimeIntrospectionAndMapNotice("gamed", global.BroadcastNotice, nil, nil, nil, nil, nil, nil, func(index uint32, message string) int {
		mapCalls++
		mapIndex, mapMessage = index, message
		return 2
	})
	for _, tc := range []struct {
		path, remote, body string
		status             int
		response           string
		globalCalls, maps  int
	}{
		{"/local/notice", "127.0.0.1:12345", "  global  ", http.StatusOK, "queued 3\n", 1, 0},
		{"/local/notice?map_index=42", "[::1]:12345", "  local  ", http.StatusOK, "queued 2\n", 1, 1},
		{"/local/notice?map_index=0", "127.0.0.1:12345", "local", http.StatusBadRequest, "", 1, 1},
		{"/local/notice?map_index=", "127.0.0.1:12345", "local", http.StatusBadRequest, "", 1, 1},
		{"/local/notice?map_index=4294967296", "127.0.0.1:12345", "local", http.StatusBadRequest, "", 1, 1},
		{"/local/notice?map_index=1&map_index=42", "127.0.0.1:12345", "local", http.StatusBadRequest, "", 1, 1},
		{"/local/notice?map_indx=42", "127.0.0.1:12345", "local", http.StatusBadRequest, "", 1, 1},
		{"/local/notice?map_index=1", "203.0.113.10:12345", "local", http.StatusForbidden, "", 1, 1},
		{"/local/notice?map_index=1", "127.0.0.1:12345", "  ", http.StatusBadRequest, "", 1, 1},
	} {
		req := httptest.NewRequest(http.MethodPost, tc.path, strings.NewReader(tc.body))
		req.RemoteAddr = tc.remote
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != tc.status || (tc.response != "" && rec.Body.String() != tc.response) || global.calls != tc.globalCalls || mapCalls != tc.maps {
			t.Fatalf("%s (%q): status=%d body=%q global=%d map=%d", tc.path, tc.remote, rec.Code, rec.Body.String(), global.calls, mapCalls)
		}
	}
	if mapIndex != 42 || mapMessage != "local" {
		t.Fatalf("map callback got index=%d message=%q", mapIndex, mapMessage)
	}
	// An unmounted map callback must never send a scoped request as global.
	legacy := NewPprofMuxWithLocalNotice("gamed", global.BroadcastNotice)
	req := httptest.NewRequest(http.MethodPost, "/local/notice?map_index=1", strings.NewReader("local"))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()
	legacy.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest || global.calls != 1 {
		t.Fatalf("unmounted map scope: status=%d global=%d", rec.Code, global.calls)
	}
}

func TestLocalNoticeEndpointChannelScopeValidation(t *testing.T) {
	globalCalls, mapCalls, channelCalls := 0, 0, 0
	mux := NewPprofMuxWithLocalRuntimeIntrospectionAndScopedNotice("gamed", func(string) int { globalCalls++; return 3 }, nil, nil, nil, nil, nil, nil,
		func(uint32, string) int { mapCalls++; return 1 },
		func(id uint8, message string) (int, bool) {
			channelCalls++
			if message != "hello" {
				t.Fatalf("message %q", message)
			}
			return 2, id == 7
		})
	for _, tc := range []struct {
		method, target, remote, body string
		status                       int
		channels                     int
	}{
		{"POST", "/local/notice?channel_id=7", "127.0.0.1:42", " hello ", 200, 1},
		{"POST", "/local/notice?channel_id=8", "127.0.0.1:42", "hello", 400, 2},
		{"POST", "/local/notice?channel_id=0", "127.0.0.1:42", "hello", 400, 2},
		{"POST", "/local/notice?channel_id=256", "127.0.0.1:42", "hello", 400, 2},
		{"POST", "/local/notice?channel_id=-1", "127.0.0.1:42", "hello", 400, 2},
		{"POST", "/local/notice?channel_id=", "127.0.0.1:42", "hello", 400, 2},
		{"POST", "/local/notice?channel_id=7&channel_id=7", "127.0.0.1:42", "hello", 400, 2},
		{"POST", "/local/notice?channel_id=7&map_index=1", "127.0.0.1:42", "hello", 400, 2},
		{"POST", "/local/notice?channel_id=7&other=1", "127.0.0.1:42", "hello", 400, 2},
		{"POST", "/local/notice?channel_id=7;map_index=1", "127.0.0.1:42", "hello", 400, 2},
		{"POST", "/local/notice?channel_id=7&", "127.0.0.1:42", "hello", 400, 2},
		{"POST", "/local/notice?", "127.0.0.1:42", "hello", 400, 2},
		{"GET", "/local/notice?channel_id=7", "127.0.0.1:42", "hello", 405, 2},
		{"POST", "/local/notice?channel_id=7", "203.0.113.1:42", "hello", 403, 2},
		{"POST", "/local/notice?channel_id=7", "127.0.0.1:42", "  ", 400, 2},
		{"POST", "/local/notice?channel_id=7", "127.0.0.1:42", string([]byte{0xff}), 400, 2},
		{"POST", "/local/notice?channel_id=7", "127.0.0.1:42", strings.Repeat("a", maxLocalNoticeBodyBytes+1), 413, 2},
	} {
		req := httptest.NewRequest(tc.method, tc.target, strings.NewReader(tc.body))
		req.RemoteAddr = tc.remote
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != tc.status || channelCalls != tc.channels || globalCalls != 0 || mapCalls != 0 {
			t.Fatalf("%s: status=%d calls=%d global=%d map=%d", tc.target, rec.Code, channelCalls, globalCalls, mapCalls)
		}
		if tc.status == 200 && rec.Body.String() != "queued 2\n" {
			t.Fatalf("body %q", rec.Body.String())
		}
	}
	legacy := NewPprofMuxWithLocalNotice("gamed", func(string) int { globalCalls++; return 1 })
	req := httptest.NewRequest("POST", "/local/notice?channel_id=7", strings.NewReader("hello"))
	req.RemoteAddr = "127.0.0.1:42"
	rec := httptest.NewRecorder()
	legacy.ServeHTTP(rec, req)
	if rec.Code != 400 || globalCalls != 0 {
		t.Fatalf("missing callback: status=%d global=%d", rec.Code, globalCalls)
	}
}

func TestLocalNoticeEndpointRejectsNonLoopbackRemoteAddr(t *testing.T) {
	broadcaster := &stubNoticeBroadcaster{delivered: 1}
	mux := NewPprofMuxWithLocalNotice("gamed", broadcaster.BroadcastNotice)

	req := httptest.NewRequest(http.MethodPost, "/local/notice", strings.NewReader("server maintenance"))
	req.RemoteAddr = "203.0.113.10:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected status %d, got %d", http.StatusForbidden, rec.Code)
	}
	if broadcaster.calls != 0 {
		t.Fatalf("expected broadcaster not to be called, got %d", broadcaster.calls)
	}
}

func TestLocalNoticeEndpointRejectsWrongMethod(t *testing.T) {
	broadcaster := &stubNoticeBroadcaster{delivered: 1}
	mux := NewPprofMuxWithLocalNotice("gamed", broadcaster.BroadcastNotice)

	req := httptest.NewRequest(http.MethodGet, "/local/notice", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected status %d, got %d", http.StatusMethodNotAllowed, rec.Code)
	}
	if broadcaster.calls != 0 {
		t.Fatalf("expected broadcaster not to be called, got %d", broadcaster.calls)
	}
}

func TestLocalNoticeEndpointRejectsEmptyBody(t *testing.T) {
	broadcaster := &stubNoticeBroadcaster{delivered: 1}
	mux := NewPprofMuxWithLocalNotice("gamed", broadcaster.BroadcastNotice)

	req := httptest.NewRequest(http.MethodPost, "/local/notice", strings.NewReader(" \n	 "))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected status %d, got %d", http.StatusBadRequest, rec.Code)
	}
	if broadcaster.calls != 0 {
		t.Fatalf("expected broadcaster not to be called, got %d", broadcaster.calls)
	}
}

func TestLocalNoticeEndpointRejectsOversizedBody(t *testing.T) {
	broadcaster := &stubNoticeBroadcaster{delivered: 1}
	mux := NewPprofMuxWithLocalNotice("gamed", broadcaster.BroadcastNotice)

	req := httptest.NewRequest(http.MethodPost, "/local/notice", strings.NewReader(strings.Repeat("x", maxLocalNoticeBodyBytes+1)))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("expected status %d, got %d", http.StatusRequestEntityTooLarge, rec.Code)
	}
	if broadcaster.calls != 0 {
		t.Fatalf("expected broadcaster not to be called, got %d", broadcaster.calls)
	}
}

func TestLocalNoticeEndpointRejectsInvalidUTF8Body(t *testing.T) {
	broadcaster := &stubNoticeBroadcaster{delivered: 1}
	mux := NewPprofMuxWithLocalNotice("gamed", broadcaster.BroadcastNotice)

	req := httptest.NewRequest(http.MethodPost, "/local/notice", bytes.NewReader([]byte{0xff, 'n', 'o', 't', 'i', 'c', 'e'}))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected status %d, got %d", http.StatusBadRequest, rec.Code)
	}
	if broadcaster.calls != 0 {
		t.Fatalf("expected broadcaster not to be called, got %d", broadcaster.calls)
	}
}

func TestLocalRelocateEndpointRelocatesConnectedCharacterForLoopbackPost(t *testing.T) {
	relocator := &stubCharacterRelocator{relocated: true}
	mux := NewPprofMuxWithLocalRelocation("gamed", nil, relocator.RelocateCharacter)

	req := httptest.NewRequest(http.MethodPost, "/local/relocate", strings.NewReader(`{"name":"PeerTwo","map_index":42,"x":1700,"y":2800}`))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, rec.Code)
	}
	if relocator.calls != 1 || relocator.lastName != "PeerTwo" || relocator.lastMapIndex != 42 || relocator.lastX != 1700 || relocator.lastY != 2800 {
		t.Fatalf("unexpected relocator call state: %+v", relocator)
	}
	body, err := io.ReadAll(rec.Body)
	if err != nil {
		t.Fatalf("read response body: %v", err)
	}
	if string(body) != "relocated 1\n" {
		t.Fatalf("unexpected response body %q", string(body))
	}
}

func TestLocalRelocateEndpointRejectsInvalidBody(t *testing.T) {
	relocator := &stubCharacterRelocator{relocated: true}
	mux := NewPprofMuxWithLocalRelocation("gamed", nil, relocator.RelocateCharacter)

	req := httptest.NewRequest(http.MethodPost, "/local/relocate", strings.NewReader(`{"name":"PeerTwo","map_index":0,"x":1700,"y":2800}`))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected status %d, got %d", http.StatusBadRequest, rec.Code)
	}
	if relocator.calls != 0 {
		t.Fatalf("expected relocator not to be called, got %d calls", relocator.calls)
	}
}

func TestLocalRelocateEndpointRejectsTrailingJSON(t *testing.T) {
	relocator := &stubCharacterRelocator{relocated: true}
	mux := NewPprofMuxWithLocalRelocation("gamed", nil, relocator.RelocateCharacter)

	req := httptest.NewRequest(http.MethodPost, "/local/relocate", strings.NewReader(`{"name":"PeerTwo","map_index":42,"x":1700,"y":2800}{"extra":1}`))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected status %d, got %d", http.StatusBadRequest, rec.Code)
	}
	if relocator.calls != 0 {
		t.Fatalf("expected relocator not to be called, got %d calls", relocator.calls)
	}
}

func TestLocalRelocateEndpointRejectsNonLoopbackRemoteAddr(t *testing.T) {
	relocator := &stubCharacterRelocator{relocated: true}
	mux := NewPprofMuxWithLocalRelocation("gamed", nil, relocator.RelocateCharacter)

	req := httptest.NewRequest(http.MethodPost, "/local/relocate", strings.NewReader(`{"name":"PeerTwo","map_index":42,"x":1700,"y":2800}`))
	req.RemoteAddr = "198.51.100.10:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected status %d, got %d", http.StatusForbidden, rec.Code)
	}
	if relocator.calls != 0 {
		t.Fatalf("expected relocator not to be called, got %d calls", relocator.calls)
	}
}

func TestLocalRelocateEndpointReturnsNotFoundForUnknownTarget(t *testing.T) {
	relocator := &stubCharacterRelocator{relocated: false}
	mux := NewPprofMuxWithLocalRelocation("gamed", nil, relocator.RelocateCharacter)

	req := httptest.NewRequest(http.MethodPost, "/local/relocate", strings.NewReader(`{"name":"MissingPeer","map_index":42,"x":1700,"y":2800}`))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected status %d, got %d", http.StatusNotFound, rec.Code)
	}
	if relocator.calls != 1 {
		t.Fatalf("expected relocator to be called once, got %d calls", relocator.calls)
	}
}

func TestLocalTransferEndpointReturnsStructuredJSONForLoopbackPost(t *testing.T) {
	transferer := &stubCharacterTransferer{found: true, result: map[string]any{
		"applied":                       true,
		"character":                     map[string]any{"name": "PeerTwo", "map_index": uint32(1), "x": int32(1300), "y": int32(2300)},
		"target":                        map[string]any{"name": "PeerTwo", "map_index": uint32(42), "x": int32(1700), "y": int32(2800)},
		"removed_visible_peers":         []map[string]any{{"name": "PeerOne"}},
		"added_visible_peers":           []map[string]any{{"name": "PeerThree"}},
		"removed_visible_static_actors": []map[string]any{{"entity_id": uint64(1), "name": "Blacksmith"}},
		"added_visible_static_actors":   []map[string]any{{"entity_id": uint64(2), "name": "VillageGuard"}},
		"current_visible_spawn_groups":  []map[string]any{{"entity_id": uint64(3), "name": "SourcePracticeMob", "spawn_group_ref": "practice.source_mob"}},
		"target_visible_spawn_groups":   []map[string]any{{"entity_id": uint64(4), "name": "DestinationPracticeMob", "spawn_group_ref": "practice.destination_mob"}},
		"removed_visible_spawn_groups":  []map[string]any{{"entity_id": uint64(3), "name": "SourcePracticeMob", "spawn_group_ref": "practice.source_mob"}},
		"added_visible_spawn_groups":    []map[string]any{{"entity_id": uint64(4), "name": "DestinationPracticeMob", "spawn_group_ref": "practice.destination_mob"}},
		"map_occupancy_changes":         []map[string]any{{"map_index": uint32(1), "before_count": 2, "after_count": 1}, {"map_index": uint32(42), "before_count": 1, "after_count": 2}},
		"before_map_occupancy":          []map[string]any{{"map_index": uint32(1), "character_count": 2, "characters": []map[string]any{{"name": "PeerOne"}, {"name": "PeerTwo"}}, "static_actor_count": 1, "static_actors": []map[string]any{{"entity_id": uint64(1), "name": "Blacksmith"}}}, {"map_index": uint32(42), "character_count": 1, "characters": []map[string]any{{"name": "PeerThree"}}, "static_actor_count": 1, "static_actors": []map[string]any{{"entity_id": uint64(2), "name": "VillageGuard"}}}},
		"after_map_occupancy":           []map[string]any{{"map_index": uint32(1), "character_count": 1, "characters": []map[string]any{{"name": "PeerOne"}}, "static_actor_count": 1, "static_actors": []map[string]any{{"entity_id": uint64(1), "name": "Blacksmith"}}}, {"map_index": uint32(42), "character_count": 2, "characters": []map[string]any{{"name": "PeerThree"}, {"name": "PeerTwo"}}, "static_actor_count": 1, "static_actors": []map[string]any{{"entity_id": uint64(2), "name": "VillageGuard"}}}},
	}}
	mux := NewPprofMuxWithLocalRuntimeIntrospection("gamed", nil, nil, nil, transferer.TransferCharacter, nil, nil, nil)

	req := httptest.NewRequest(http.MethodPost, "/local/transfer", strings.NewReader(`{"name":"PeerTwo","map_index":42,"x":1700,"y":2800}`))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, rec.Code)
	}
	if transferer.calls != 1 || transferer.lastName != "PeerTwo" || transferer.lastMapIndex != 42 || transferer.lastX != 1700 || transferer.lastY != 2800 {
		t.Fatalf("unexpected transferer call state: %+v", transferer)
	}
	if contentType := rec.Header().Get("Content-Type"); !strings.Contains(contentType, "application/json") {
		t.Fatalf("expected application/json content type, got %q", contentType)
	}
	body, err := io.ReadAll(rec.Body)
	if err != nil {
		t.Fatalf("read response body: %v", err)
	}
	if !strings.Contains(string(body), `"applied":true`) || !strings.Contains(string(body), `"map_occupancy_changes"`) || !strings.Contains(string(body), `"before_map_occupancy"`) || !strings.Contains(string(body), `"after_map_occupancy"`) || !strings.Contains(string(body), `"removed_visible_static_actors"`) || !strings.Contains(string(body), `"added_visible_static_actors"`) || !strings.Contains(string(body), `"current_visible_spawn_groups"`) || !strings.Contains(string(body), `"target_visible_spawn_groups"`) || !strings.Contains(string(body), `"removed_visible_spawn_groups"`) || !strings.Contains(string(body), `"added_visible_spawn_groups"`) || !strings.Contains(string(body), `"spawn_group_ref":"practice.destination_mob"`) || !strings.Contains(string(body), `"static_actor_count":1`) || !strings.Contains(string(body), `"name":"PeerThree"`) || !strings.Contains(string(body), `"name":"VillageGuard"`) {
		t.Fatalf("unexpected JSON response body %q", string(body))
	}
}

func TestLocalTransferEndpointRejectsInvalidBody(t *testing.T) {
	transferer := &stubCharacterTransferer{found: true}
	mux := NewPprofMuxWithLocalRuntimeIntrospection("gamed", nil, nil, nil, transferer.TransferCharacter, nil, nil, nil)

	req := httptest.NewRequest(http.MethodPost, "/local/transfer", strings.NewReader(`{"name":"PeerTwo","map_index":0,"x":1700,"y":2800}`))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected status %d, got %d", http.StatusBadRequest, rec.Code)
	}
	if transferer.calls != 0 {
		t.Fatalf("expected transferer not to be called, got %d calls", transferer.calls)
	}
}

func TestLocalTransferEndpointRejectsNonLoopbackRemoteAddr(t *testing.T) {
	transferer := &stubCharacterTransferer{found: true}
	mux := NewPprofMuxWithLocalRuntimeIntrospection("gamed", nil, nil, nil, transferer.TransferCharacter, nil, nil, nil)

	req := httptest.NewRequest(http.MethodPost, "/local/transfer", strings.NewReader(`{"name":"PeerTwo","map_index":42,"x":1700,"y":2800}`))
	req.RemoteAddr = "198.51.100.10:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected status %d, got %d", http.StatusForbidden, rec.Code)
	}
	if transferer.calls != 0 {
		t.Fatalf("expected transferer not to be called, got %d calls", transferer.calls)
	}
}

func TestLocalTransferEndpointReturnsNotFoundForUnknownTarget(t *testing.T) {
	transferer := &stubCharacterTransferer{found: false}
	mux := NewPprofMuxWithLocalRuntimeIntrospection("gamed", nil, nil, nil, transferer.TransferCharacter, nil, nil, nil)

	req := httptest.NewRequest(http.MethodPost, "/local/transfer", strings.NewReader(`{"name":"MissingPeer","map_index":42,"x":1700,"y":2800}`))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected status %d, got %d", http.StatusNotFound, rec.Code)
	}
	if transferer.calls != 1 {
		t.Fatalf("expected transferer to be called once, got %d calls", transferer.calls)
	}
}

func TestLocalTransferEndpointRejectsWrongMethod(t *testing.T) {
	transferer := &stubCharacterTransferer{found: true}
	mux := NewPprofMuxWithLocalRuntimeIntrospection("gamed", nil, nil, nil, transferer.TransferCharacter, nil, nil, nil)

	req := httptest.NewRequest(http.MethodGet, "/local/transfer", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected status %d, got %d", http.StatusMethodNotAllowed, rec.Code)
	}
	if transferer.calls != 0 {
		t.Fatalf("expected transferer not to be called, got %d calls", transferer.calls)
	}
}

func TestLocalRelocatePreviewEndpointReturnsJSONSnapshotForLoopbackPost(t *testing.T) {
	previewer := &stubRelocationPreviewer{found: true, preview: map[string]any{
		"character":                     map[string]any{"name": "PeerTwo", "map_index": uint32(1), "x": int32(1300), "y": int32(2300)},
		"target":                        map[string]any{"name": "PeerTwo", "map_index": uint32(42), "x": int32(1700), "y": int32(2800)},
		"removed_visible_peers":         []map[string]any{{"name": "PeerOne"}},
		"added_visible_peers":           []map[string]any{{"name": "PeerThree"}},
		"removed_visible_static_actors": []map[string]any{{"entity_id": uint64(1), "name": "Blacksmith"}},
		"added_visible_static_actors":   []map[string]any{{"entity_id": uint64(2), "name": "VillageGuard"}},
		"current_visible_spawn_groups":  []map[string]any{{"entity_id": uint64(3), "name": "SourcePracticeMob", "spawn_group_ref": "practice.source_mob"}},
		"target_visible_spawn_groups":   []map[string]any{{"entity_id": uint64(4), "name": "DestinationPracticeMob", "spawn_group_ref": "practice.destination_mob"}},
		"removed_visible_spawn_groups":  []map[string]any{{"entity_id": uint64(3), "name": "SourcePracticeMob", "spawn_group_ref": "practice.source_mob"}},
		"added_visible_spawn_groups":    []map[string]any{{"entity_id": uint64(4), "name": "DestinationPracticeMob", "spawn_group_ref": "practice.destination_mob"}},
		"map_occupancy_changes":         []map[string]any{{"map_index": uint32(1), "before_count": 2, "after_count": 1}, {"map_index": uint32(42), "before_count": 1, "after_count": 2}},
		"before_map_occupancy":          []map[string]any{{"map_index": uint32(1), "character_count": 2, "characters": []map[string]any{{"name": "PeerOne"}, {"name": "PeerTwo"}}, "static_actor_count": 1, "static_actors": []map[string]any{{"entity_id": uint64(1), "name": "Blacksmith"}}}, {"map_index": uint32(42), "character_count": 1, "characters": []map[string]any{{"name": "PeerThree"}}, "static_actor_count": 1, "static_actors": []map[string]any{{"entity_id": uint64(2), "name": "VillageGuard"}}}},
		"after_map_occupancy":           []map[string]any{{"map_index": uint32(1), "character_count": 1, "characters": []map[string]any{{"name": "PeerOne"}}, "static_actor_count": 1, "static_actors": []map[string]any{{"entity_id": uint64(1), "name": "Blacksmith"}}}, {"map_index": uint32(42), "character_count": 2, "characters": []map[string]any{{"name": "PeerThree"}, {"name": "PeerTwo"}}, "static_actor_count": 1, "static_actors": []map[string]any{{"entity_id": uint64(2), "name": "VillageGuard"}}}},
	}}
	mux := NewPprofMuxWithLocalRuntimeIntrospection("gamed", nil, nil, previewer.PreviewRelocation, nil, nil, nil, nil)

	req := httptest.NewRequest(http.MethodPost, "/local/relocate-preview", strings.NewReader(`{"name":"PeerTwo","map_index":42,"x":1700,"y":2800}`))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, rec.Code)
	}
	if previewer.calls != 1 || previewer.lastName != "PeerTwo" || previewer.lastMapIndex != 42 || previewer.lastX != 1700 || previewer.lastY != 2800 {
		t.Fatalf("unexpected previewer call state: %+v", previewer)
	}
	if contentType := rec.Header().Get("Content-Type"); !strings.Contains(contentType, "application/json") {
		t.Fatalf("expected application/json content type, got %q", contentType)
	}
	body, err := io.ReadAll(rec.Body)
	if err != nil {
		t.Fatalf("read response body: %v", err)
	}
	if !strings.Contains(string(body), `"removed_visible_peers"`) || !strings.Contains(string(body), `"map_occupancy_changes"`) || !strings.Contains(string(body), `"before_map_occupancy"`) || !strings.Contains(string(body), `"after_map_occupancy"`) || !strings.Contains(string(body), `"removed_visible_static_actors"`) || !strings.Contains(string(body), `"added_visible_static_actors"`) || !strings.Contains(string(body), `"current_visible_spawn_groups"`) || !strings.Contains(string(body), `"target_visible_spawn_groups"`) || !strings.Contains(string(body), `"removed_visible_spawn_groups"`) || !strings.Contains(string(body), `"added_visible_spawn_groups"`) || !strings.Contains(string(body), `"spawn_group_ref":"practice.destination_mob"`) || !strings.Contains(string(body), `"static_actor_count":1`) || !strings.Contains(string(body), `"name":"PeerThree"`) || !strings.Contains(string(body), `"name":"VillageGuard"`) {
		t.Fatalf("unexpected JSON response body %q", string(body))
	}
}

func TestLocalRelocatePreviewEndpointRejectsInvalidBody(t *testing.T) {
	previewer := &stubRelocationPreviewer{found: true}
	mux := NewPprofMuxWithLocalRuntimeIntrospection("gamed", nil, nil, previewer.PreviewRelocation, nil, nil, nil, nil)

	req := httptest.NewRequest(http.MethodPost, "/local/relocate-preview", strings.NewReader(`{"name":"PeerTwo","map_index":0,"x":1700,"y":2800}`))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected status %d, got %d", http.StatusBadRequest, rec.Code)
	}
	if previewer.calls != 0 {
		t.Fatalf("expected previewer not to be called, got %d calls", previewer.calls)
	}
}

func TestLocalRelocatePreviewEndpointRejectsNonLoopbackRemoteAddr(t *testing.T) {
	previewer := &stubRelocationPreviewer{found: true}
	mux := NewPprofMuxWithLocalRuntimeIntrospection("gamed", nil, nil, previewer.PreviewRelocation, nil, nil, nil, nil)

	req := httptest.NewRequest(http.MethodPost, "/local/relocate-preview", strings.NewReader(`{"name":"PeerTwo","map_index":42,"x":1700,"y":2800}`))
	req.RemoteAddr = "198.51.100.10:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected status %d, got %d", http.StatusForbidden, rec.Code)
	}
	if previewer.calls != 0 {
		t.Fatalf("expected previewer not to be called, got %d calls", previewer.calls)
	}
}

func TestLocalRelocatePreviewEndpointReturnsNotFoundForUnknownTarget(t *testing.T) {
	previewer := &stubRelocationPreviewer{found: false}
	mux := NewPprofMuxWithLocalRuntimeIntrospection("gamed", nil, nil, previewer.PreviewRelocation, nil, nil, nil, nil)

	req := httptest.NewRequest(http.MethodPost, "/local/relocate-preview", strings.NewReader(`{"name":"MissingPeer","map_index":42,"x":1700,"y":2800}`))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected status %d, got %d", http.StatusNotFound, rec.Code)
	}
	if previewer.calls != 1 {
		t.Fatalf("expected previewer to be called once, got %d calls", previewer.calls)
	}
}

func TestLocalRelocatePreviewEndpointRejectsWrongMethod(t *testing.T) {
	previewer := &stubRelocationPreviewer{found: true}
	mux := NewPprofMuxWithLocalRuntimeIntrospection("gamed", nil, nil, previewer.PreviewRelocation, nil, nil, nil, nil)

	req := httptest.NewRequest(http.MethodGet, "/local/relocate-preview", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected status %d, got %d", http.StatusMethodNotAllowed, rec.Code)
	}
	if previewer.calls != 0 {
		t.Fatalf("expected previewer not to be called, got %d calls", previewer.calls)
	}
}

func TestLocalPlayersEndpointReturnsJSONSnapshotForLoopbackGet(t *testing.T) {
	snapshotter := &stubConnectedCharactersSnapshotter{characters: []map[string]any{{"name": "Alpha", "map_index": 42, "x": int32(1700), "y": int32(2800)}, {"name": "Zulu", "map_index": uint32(1), "x": int32(1100), "y": int32(2100)}}}
	mux := NewPprofMuxWithLocalRuntimeSnapshot("gamed", nil, nil, snapshotter.ConnectedCharacters)

	req := httptest.NewRequest(http.MethodGet, "/local/players", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, rec.Code)
	}
	if snapshotter.calls != 1 {
		t.Fatalf("expected snapshotter to be called once, got %d calls", snapshotter.calls)
	}
	if contentType := rec.Header().Get("Content-Type"); !strings.Contains(contentType, "application/json") {
		t.Fatalf("expected application/json content type, got %q", contentType)
	}
	body, err := io.ReadAll(rec.Body)
	if err != nil {
		t.Fatalf("read response body: %v", err)
	}
	if !strings.Contains(string(body), `"name":"Alpha"`) || !strings.Contains(string(body), `"name":"Zulu"`) {
		t.Fatalf("unexpected JSON response body %q", string(body))
	}
}

func TestLocalPlayersEndpointRejectsNonLoopbackRemoteAddr(t *testing.T) {
	snapshotter := &stubConnectedCharactersSnapshotter{}
	mux := NewPprofMuxWithLocalRuntimeSnapshot("gamed", nil, nil, snapshotter.ConnectedCharacters)

	req := httptest.NewRequest(http.MethodGet, "/local/players", nil)
	req.RemoteAddr = "198.51.100.10:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected status %d, got %d", http.StatusForbidden, rec.Code)
	}
	if snapshotter.calls != 0 {
		t.Fatalf("expected snapshotter not to be called, got %d calls", snapshotter.calls)
	}
}

func TestLocalPlayersEndpointRejectsWrongMethod(t *testing.T) {
	snapshotter := &stubConnectedCharactersSnapshotter{}
	mux := NewPprofMuxWithLocalRuntimeSnapshot("gamed", nil, nil, snapshotter.ConnectedCharacters)

	req := httptest.NewRequest(http.MethodPost, "/local/players", strings.NewReader("ignored"))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected status %d, got %d", http.StatusMethodNotAllowed, rec.Code)
	}
	if snapshotter.calls != 0 {
		t.Fatalf("expected snapshotter not to be called, got %d calls", snapshotter.calls)
	}
}

func TestLocalPlayerEndpointReturnsExactSnapshotForLoopbackGet(t *testing.T) {
	snapshotter := &stubNamedSnapshotter{snapshots: map[string]any{"Mkmk Sura": map[string]any{"name": "Mkmk Sura", "map_index": uint32(42), "x": int32(1700), "y": int32(2800)}}}
	mux := RegisterLocalConnectedCharacterEndpoint(NewPprofMux("gamed"), snapshotter.Snapshot)

	req := httptest.NewRequest(http.MethodGet, "/local/players/Mkmk%20Sura", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, rec.Code)
	}
	if snapshotter.calls != 1 || snapshotter.lastName != "Mkmk Sura" {
		t.Fatalf("expected decoded player snapshot name Mkmk Sura, got calls=%d name=%q", snapshotter.calls, snapshotter.lastName)
	}
	body, err := io.ReadAll(rec.Body)
	if err != nil {
		t.Fatalf("read response body: %v", err)
	}
	if !strings.Contains(string(body), `"name":"Mkmk Sura"`) || !strings.Contains(string(body), `"map_index":42`) {
		t.Fatalf("unexpected JSON response body %q", string(body))
	}
}

func TestLocalPlayersCollectionAndExactEndpointsCoexist(t *testing.T) {
	collection := &stubConnectedCharactersSnapshotter{characters: []map[string]any{{"name": "Alpha"}}}
	exact := &stubNamedSnapshotter{snapshots: map[string]any{"Alpha": map[string]any{"name": "Alpha", "map_index": uint32(1)}}}
	mux := NewPprofMuxWithLocalRuntimeSnapshot("gamed", nil, nil, collection.ConnectedCharacters)
	mux = RegisterLocalConnectedCharacterEndpoint(mux, exact.Snapshot)

	collectionReq := httptest.NewRequest(http.MethodGet, "/local/players", nil)
	collectionReq.RemoteAddr = "127.0.0.1:12345"
	collectionRec := httptest.NewRecorder()
	mux.ServeHTTP(collectionRec, collectionReq)
	if collectionRec.Code != http.StatusOK {
		t.Fatalf("expected collection status %d, got %d", http.StatusOK, collectionRec.Code)
	}
	if collection.calls != 1 || exact.calls != 0 {
		t.Fatalf("expected collection handler only, got collection=%d exact=%d", collection.calls, exact.calls)
	}

	exactReq := httptest.NewRequest(http.MethodGet, "/local/players/Alpha", nil)
	exactReq.RemoteAddr = "127.0.0.1:12345"
	exactRec := httptest.NewRecorder()
	mux.ServeHTTP(exactRec, exactReq)
	if exactRec.Code != http.StatusOK {
		t.Fatalf("expected exact status %d, got %d", http.StatusOK, exactRec.Code)
	}
	if collection.calls != 1 || exact.calls != 1 || exact.lastName != "Alpha" {
		t.Fatalf("expected exact handler after collection, got collection=%d exact=%d name=%q", collection.calls, exact.calls, exact.lastName)
	}
}

func TestLocalPlayerEndpointRejectsInvalidCharacterName(t *testing.T) {
	snapshotter := &stubNamedSnapshotter{}
	mux := RegisterLocalConnectedCharacterEndpoint(NewPprofMux("gamed"), snapshotter.Snapshot)

	req := httptest.NewRequest(http.MethodGet, "/local/players/Mkmk%2FSura", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected status %d, got %d", http.StatusBadRequest, rec.Code)
	}
	if snapshotter.calls != 0 {
		t.Fatalf("expected player snapshotter not to be called, got %d calls", snapshotter.calls)
	}
}

func TestLocalPlayerEndpointReturnsNotFoundForMissingCharacter(t *testing.T) {
	snapshotter := &stubNamedSnapshotter{snapshots: map[string]any{}}
	mux := RegisterLocalConnectedCharacterEndpoint(NewPprofMux("gamed"), snapshotter.Snapshot)

	req := httptest.NewRequest(http.MethodGet, "/local/players/Missing", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected status %d, got %d", http.StatusNotFound, rec.Code)
	}
	if snapshotter.calls != 1 || snapshotter.lastName != "Missing" {
		t.Fatalf("expected player snapshotter to be called for Missing, got calls=%d name=%q", snapshotter.calls, snapshotter.lastName)
	}
}

func TestLocalPlayerEndpointRejectsNonLoopbackRemoteAddr(t *testing.T) {
	snapshotter := &stubNamedSnapshotter{}
	mux := RegisterLocalConnectedCharacterEndpoint(NewPprofMux("gamed"), snapshotter.Snapshot)

	req := httptest.NewRequest(http.MethodGet, "/local/players/MkmkSura", nil)
	req.RemoteAddr = "198.51.100.10:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected status %d, got %d", http.StatusForbidden, rec.Code)
	}
	if snapshotter.calls != 0 {
		t.Fatalf("expected player snapshotter not to be called, got %d calls", snapshotter.calls)
	}
}

func TestLocalPlayerEndpointRejectsWrongMethod(t *testing.T) {
	snapshotter := &stubNamedSnapshotter{}
	mux := RegisterLocalConnectedCharacterEndpoint(NewPprofMux("gamed"), snapshotter.Snapshot)

	req := httptest.NewRequest(http.MethodPost, "/local/players/MkmkSura", strings.NewReader("ignored"))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected status %d, got %d", http.StatusMethodNotAllowed, rec.Code)
	}
	if snapshotter.calls != 0 {
		t.Fatalf("expected player snapshotter not to be called, got %d calls", snapshotter.calls)
	}
}

func TestLocalVisibilityEndpointReturnsJSONSnapshotForLoopbackGet(t *testing.T) {
	snapshotter := &stubCharacterVisibilitySnapshotter{snapshots: []map[string]any{{"name": "Alpha", "map_index": 42, "visible_peers": []map[string]any{{"name": "PeerTwo", "map_index": 42}}}, {"name": "Zulu", "map_index": uint32(1), "visible_peers": []map[string]any{}}}}
	mux := NewPprofMuxWithLocalRuntimeIntrospection("gamed", nil, nil, nil, nil, nil, snapshotter.CharacterVisibility, nil)

	req := httptest.NewRequest(http.MethodGet, "/local/visibility", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, rec.Code)
	}
	if snapshotter.calls != 1 {
		t.Fatalf("expected visibility snapshotter to be called once, got %d calls", snapshotter.calls)
	}
	if contentType := rec.Header().Get("Content-Type"); !strings.Contains(contentType, "application/json") {
		t.Fatalf("expected application/json content type, got %q", contentType)
	}
	body, err := io.ReadAll(rec.Body)
	if err != nil {
		t.Fatalf("read response body: %v", err)
	}
	if !strings.Contains(string(body), `"name":"Alpha"`) || !strings.Contains(string(body), `"visible_peers":[`) || !strings.Contains(string(body), `"name":"PeerTwo"`) {
		t.Fatalf("unexpected JSON response body %q", string(body))
	}
}

func TestLocalVisibilityEndpointRejectsNonLoopbackRemoteAddr(t *testing.T) {
	snapshotter := &stubCharacterVisibilitySnapshotter{}
	mux := NewPprofMuxWithLocalRuntimeIntrospection("gamed", nil, nil, nil, nil, nil, snapshotter.CharacterVisibility, nil)

	req := httptest.NewRequest(http.MethodGet, "/local/visibility", nil)
	req.RemoteAddr = "198.51.100.10:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected status %d, got %d", http.StatusForbidden, rec.Code)
	}
	if snapshotter.calls != 0 {
		t.Fatalf("expected visibility snapshotter not to be called, got %d calls", snapshotter.calls)
	}
}

func TestLocalVisibilityEndpointRejectsWrongMethod(t *testing.T) {
	snapshotter := &stubCharacterVisibilitySnapshotter{}
	mux := NewPprofMuxWithLocalRuntimeIntrospection("gamed", nil, nil, nil, nil, nil, snapshotter.CharacterVisibility, nil)

	req := httptest.NewRequest(http.MethodPost, "/local/visibility", strings.NewReader("ignored"))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected status %d, got %d", http.StatusMethodNotAllowed, rec.Code)
	}
	if snapshotter.calls != 0 {
		t.Fatalf("expected visibility snapshotter not to be called, got %d calls", snapshotter.calls)
	}
}

func TestLocalMapOccupancyEndpointReturnsJSONSnapshotForLoopbackGet(t *testing.T) {
	lookup := &stubMapOccupancyLookup{snapshots: map[uint32]any{
		42: map[string]any{
			"map_index":          uint32(42),
			"character_count":    1,
			"characters":         []map[string]any{{"name": "Alpha"}},
			"static_actor_count": 1,
			"static_actors":      []map[string]any{{"entity_id": uint64(77), "name": "TrainingDummy"}},
			"spawn_group_count":  1,
			"spawn_groups":       []map[string]any{{"entity_id": uint64(88), "name": "PracticeMob", "spawn_group_ref": "practice.map_mob"}},
		},
	}}
	mux := RegisterLocalMapOccupancyEndpoint(NewPprofMux("gamed"), lookup.MapOccupancy)

	req := httptest.NewRequest(http.MethodGet, "/local/maps/42", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, rec.Code)
	}
	if lookup.calls != 1 || lookup.lastMapIndex != 42 {
		t.Fatalf("expected map occupancy lookup for map 42 once, got calls=%d map_index=%d", lookup.calls, lookup.lastMapIndex)
	}
	if contentType := rec.Header().Get("Content-Type"); !strings.Contains(contentType, "application/json") {
		t.Fatalf("expected application/json content type, got %q", contentType)
	}
	body := rec.Body.String()
	for _, want := range []string{`"map_index":42`, `"character_count":1`, `"name":"Alpha"`, `"static_actors":[`, `"spawn_group_count":1`, `"spawn_groups":[`, `"spawn_group_ref":"practice.map_mob"`} {
		if !strings.Contains(body, want) {
			t.Fatalf("expected response body to contain %s, got %q", want, body)
		}
	}
}

func TestLocalMapOccupancyStaticActorsEndpointReturnsMapLocalStaticActorsForLoopbackGet(t *testing.T) {
	lookup := &stubMapStaticActorsLookup{snapshots: map[uint32]any{
		42: []map[string]any{{"entity_id": uint64(77), "name": "TrainingDummy"}},
	}}
	mux := RegisterLocalMapStaticActorsEndpoint(NewPprofMux("gamed"), lookup.MapStaticActors)

	req := httptest.NewRequest(http.MethodGet, "/local/maps/42/static-actors", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, rec.Code)
	}
	if lookup.calls != 1 || lookup.lastMapIndex != 42 {
		t.Fatalf("expected map static-actor lookup for map 42 once, got calls=%d map_index=%d", lookup.calls, lookup.lastMapIndex)
	}
	if contentType := rec.Header().Get("Content-Type"); !strings.Contains(contentType, "application/json") {
		t.Fatalf("expected application/json content type, got %q", contentType)
	}
	body := rec.Body.String()
	if !strings.Contains(body, `"name":"TrainingDummy"`) || !strings.Contains(body, `"entity_id":77`) {
		t.Fatalf("unexpected JSON response body %q", body)
	}
}

func TestLocalMapOccupancyStaticActorsEndpointRejectsInvalidMapIndex(t *testing.T) {
	lookup := &stubMapStaticActorsLookup{}
	mux := RegisterLocalMapStaticActorsEndpoint(NewPprofMux("gamed"), lookup.MapStaticActors)

	req := httptest.NewRequest(http.MethodGet, "/local/maps/not-a-map/static-actors", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected status %d, got %d", http.StatusBadRequest, rec.Code)
	}
	if lookup.calls != 0 {
		t.Fatalf("expected map static-actor lookup not to be called, got %d calls", lookup.calls)
	}
}

func TestLocalMapOccupancyStaticActorsEndpointRejectsNonLoopbackRemoteAddr(t *testing.T) {
	lookup := &stubMapStaticActorsLookup{}
	mux := RegisterLocalMapStaticActorsEndpoint(NewPprofMux("gamed"), lookup.MapStaticActors)

	req := httptest.NewRequest(http.MethodGet, "/local/maps/42/static-actors", nil)
	req.RemoteAddr = "198.51.100.10:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected status %d, got %d", http.StatusForbidden, rec.Code)
	}
	if lookup.calls != 0 {
		t.Fatalf("expected map static-actor lookup not to be called, got %d calls", lookup.calls)
	}
}

func TestLocalMapOccupancyStaticActorsEndpointRejectsWrongMethod(t *testing.T) {
	lookup := &stubMapStaticActorsLookup{}
	mux := RegisterLocalMapStaticActorsEndpoint(NewPprofMux("gamed"), lookup.MapStaticActors)

	req := httptest.NewRequest(http.MethodPost, "/local/maps/42/static-actors", strings.NewReader("ignored"))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected status %d, got %d", http.StatusMethodNotAllowed, rec.Code)
	}
	if lookup.calls != 0 {
		t.Fatalf("expected map static-actor lookup not to be called, got %d calls", lookup.calls)
	}
}

func TestLocalMapOccupancyStaticActorsEndpointReturnsNotFoundForMissingMap(t *testing.T) {
	lookup := &stubMapStaticActorsLookup{snapshots: map[uint32]any{}}
	mux := RegisterLocalMapStaticActorsEndpoint(NewPprofMux("gamed"), lookup.MapStaticActors)

	req := httptest.NewRequest(http.MethodGet, "/local/maps/42/static-actors", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected status %d, got %d", http.StatusNotFound, rec.Code)
	}
	if lookup.calls != 1 || lookup.lastMapIndex != 42 {
		t.Fatalf("expected map static-actor lookup for map 42 once, got calls=%d map_index=%d", lookup.calls, lookup.lastMapIndex)
	}
}

func TestLocalMapOccupancySpawnGroupsEndpointReturnsMapLocalSpawnGroupsForLoopbackGet(t *testing.T) {
	lookup := &stubMapSpawnGroupsLookup{snapshots: map[uint32]any{
		42: []map[string]any{{"entity_id": uint64(88), "name": "PracticeMob", "spawn_group_ref": "practice.map_mob"}},
	}}
	mux := RegisterLocalMapSpawnGroupsEndpoint(NewPprofMux("gamed"), lookup.MapSpawnGroups)

	req := httptest.NewRequest(http.MethodGet, "/local/maps/42/spawn-groups", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, rec.Code)
	}
	if lookup.calls != 1 || lookup.lastMapIndex != 42 {
		t.Fatalf("expected map spawn-group lookup for map 42 once, got calls=%d map_index=%d", lookup.calls, lookup.lastMapIndex)
	}
	if contentType := rec.Header().Get("Content-Type"); !strings.Contains(contentType, "application/json") {
		t.Fatalf("expected application/json content type, got %q", contentType)
	}
	body := rec.Body.String()
	if !strings.Contains(body, `"spawn_group_ref":"practice.map_mob"`) || !strings.Contains(body, `"entity_id":88`) {
		t.Fatalf("unexpected JSON response body %q", body)
	}
}

func TestLocalMapOccupancySpawnGroupLeashesEndpointReturnsMapLocalLeashesForLoopbackGet(t *testing.T) {
	lookup := &stubMapSpawnGroupLeashesLookup{snapshots: map[uint32]any{
		42: []map[string]any{{"actor": map[string]any{"entity_id": uint64(88), "name": "PracticeMob", "spawn_group_ref": "practice.map_mob"}, "status": "return_required", "return_required": true}},
	}}
	mux := RegisterLocalMapSpawnGroupLeashesEndpoint(NewPprofMux("gamed"), lookup.MapSpawnGroupLeashes)

	req := httptest.NewRequest(http.MethodGet, "/local/maps/42/spawn-group-leashes?radius=400", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, rec.Code)
	}
	if lookup.calls != 1 || lookup.lastMapIndex != 42 || lookup.lastRadius != 400 {
		t.Fatalf("expected map spawn-group leash lookup for map 42/radius 400 once, got calls=%d map_index=%d radius=%d", lookup.calls, lookup.lastMapIndex, lookup.lastRadius)
	}
	if contentType := rec.Header().Get("Content-Type"); !strings.Contains(contentType, "application/json") {
		t.Fatalf("expected application/json content type, got %q", contentType)
	}
	body := rec.Body.String()
	if !strings.Contains(body, `"spawn_group_ref":"practice.map_mob"`) || !strings.Contains(body, `"status":"return_required"`) || !strings.Contains(body, `"return_required":true`) {
		t.Fatalf("unexpected JSON response body %q", body)
	}
}

func TestLocalMapOccupancySpawnGroupLeashesEndpointRejectsInvalidRadius(t *testing.T) {
	lookup := &stubMapSpawnGroupLeashesLookup{}
	mux := RegisterLocalMapSpawnGroupLeashesEndpoint(NewPprofMux("gamed"), lookup.MapSpawnGroupLeashes)

	req := httptest.NewRequest(http.MethodGet, "/local/maps/42/spawn-group-leashes?radius=0", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected status %d, got %d", http.StatusBadRequest, rec.Code)
	}
	if lookup.calls != 0 {
		t.Fatalf("expected map spawn-group leash lookup not to be called, got %d calls", lookup.calls)
	}
}

func TestLocalMapOccupancySpawnGroupLeashesEndpointRejectsInvalidMapIndex(t *testing.T) {
	lookup := &stubMapSpawnGroupLeashesLookup{}
	mux := RegisterLocalMapSpawnGroupLeashesEndpoint(NewPprofMux("gamed"), lookup.MapSpawnGroupLeashes)

	req := httptest.NewRequest(http.MethodGet, "/local/maps/not-a-map/spawn-group-leashes?radius=400", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected status %d, got %d", http.StatusBadRequest, rec.Code)
	}
	if lookup.calls != 0 {
		t.Fatalf("expected map spawn-group leash lookup not to be called, got %d calls", lookup.calls)
	}
}

func TestLocalMapOccupancySpawnGroupLeashesEndpointRejectsNonLoopbackRemoteAddr(t *testing.T) {
	lookup := &stubMapSpawnGroupLeashesLookup{}
	mux := RegisterLocalMapSpawnGroupLeashesEndpoint(NewPprofMux("gamed"), lookup.MapSpawnGroupLeashes)

	req := httptest.NewRequest(http.MethodGet, "/local/maps/42/spawn-group-leashes?radius=400", nil)
	req.RemoteAddr = "198.51.100.10:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected status %d, got %d", http.StatusForbidden, rec.Code)
	}
	if lookup.calls != 0 {
		t.Fatalf("expected map spawn-group leash lookup not to be called, got %d calls", lookup.calls)
	}
}

func TestLocalMapOccupancySpawnGroupLeashesEndpointRejectsWrongMethod(t *testing.T) {
	lookup := &stubMapSpawnGroupLeashesLookup{}
	mux := RegisterLocalMapSpawnGroupLeashesEndpoint(NewPprofMux("gamed"), lookup.MapSpawnGroupLeashes)

	req := httptest.NewRequest(http.MethodPost, "/local/maps/42/spawn-group-leashes?radius=400", strings.NewReader("ignored"))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected status %d, got %d", http.StatusMethodNotAllowed, rec.Code)
	}
	if lookup.calls != 0 {
		t.Fatalf("expected map spawn-group leash lookup not to be called, got %d calls", lookup.calls)
	}
}

func TestLocalMapOccupancySpawnGroupLeashesEndpointReturnsNotFoundForMissingMap(t *testing.T) {
	lookup := &stubMapSpawnGroupLeashesLookup{snapshots: map[uint32]any{}}
	mux := RegisterLocalMapSpawnGroupLeashesEndpoint(NewPprofMux("gamed"), lookup.MapSpawnGroupLeashes)

	req := httptest.NewRequest(http.MethodGet, "/local/maps/42/spawn-group-leashes?radius=400", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected status %d, got %d", http.StatusNotFound, rec.Code)
	}
	if lookup.calls != 1 || lookup.lastMapIndex != 42 || lookup.lastRadius != 400 {
		t.Fatalf("expected map spawn-group leash lookup for map 42/radius 400 once, got calls=%d map_index=%d radius=%d", lookup.calls, lookup.lastMapIndex, lookup.lastRadius)
	}
}

func TestLocalMapOccupancySpawnGroupsEndpointRejectsInvalidMapIndex(t *testing.T) {
	lookup := &stubMapSpawnGroupsLookup{}
	mux := RegisterLocalMapSpawnGroupsEndpoint(NewPprofMux("gamed"), lookup.MapSpawnGroups)

	req := httptest.NewRequest(http.MethodGet, "/local/maps/not-a-map/spawn-groups", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected status %d, got %d", http.StatusBadRequest, rec.Code)
	}
	if lookup.calls != 0 {
		t.Fatalf("expected map spawn-group lookup not to be called, got %d calls", lookup.calls)
	}
}

func TestLocalMapOccupancySpawnGroupsEndpointRejectsNonLoopbackRemoteAddr(t *testing.T) {
	lookup := &stubMapSpawnGroupsLookup{}
	mux := RegisterLocalMapSpawnGroupsEndpoint(NewPprofMux("gamed"), lookup.MapSpawnGroups)

	req := httptest.NewRequest(http.MethodGet, "/local/maps/42/spawn-groups", nil)
	req.RemoteAddr = "198.51.100.10:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected status %d, got %d", http.StatusForbidden, rec.Code)
	}
	if lookup.calls != 0 {
		t.Fatalf("expected map spawn-group lookup not to be called, got %d calls", lookup.calls)
	}
}

func TestLocalMapOccupancySpawnGroupsEndpointRejectsWrongMethod(t *testing.T) {
	lookup := &stubMapSpawnGroupsLookup{}
	mux := RegisterLocalMapSpawnGroupsEndpoint(NewPprofMux("gamed"), lookup.MapSpawnGroups)

	req := httptest.NewRequest(http.MethodPost, "/local/maps/42/spawn-groups", strings.NewReader("ignored"))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected status %d, got %d", http.StatusMethodNotAllowed, rec.Code)
	}
	if lookup.calls != 0 {
		t.Fatalf("expected map spawn-group lookup not to be called, got %d calls", lookup.calls)
	}
}

func TestLocalMapOccupancySpawnGroupsEndpointReturnsNotFoundForMissingMap(t *testing.T) {
	lookup := &stubMapSpawnGroupsLookup{snapshots: map[uint32]any{}}
	mux := RegisterLocalMapSpawnGroupsEndpoint(NewPprofMux("gamed"), lookup.MapSpawnGroups)

	req := httptest.NewRequest(http.MethodGet, "/local/maps/42/spawn-groups", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected status %d, got %d", http.StatusNotFound, rec.Code)
	}
	if lookup.calls != 1 || lookup.lastMapIndex != 42 {
		t.Fatalf("expected map spawn-group lookup for map 42 once, got calls=%d map_index=%d", lookup.calls, lookup.lastMapIndex)
	}
}

func TestLocalMapOccupancyAndMapSpawnGroupsEndpointsCoexist(t *testing.T) {
	occupancy := &stubMapOccupancyLookup{snapshots: map[uint32]any{42: map[string]any{"map_index": uint32(42), "character_count": 1}}}
	spawnGroups := &stubMapSpawnGroupsLookup{snapshots: map[uint32]any{42: []map[string]any{{"entity_id": uint64(88), "spawn_group_ref": "practice.map_mob"}}}}
	mux := RegisterLocalMapOccupancyEndpoint(NewPprofMux("gamed"), occupancy.MapOccupancy)
	mux = RegisterLocalMapSpawnGroupsEndpoint(mux, spawnGroups.MapSpawnGroups)

	occupancyReq := httptest.NewRequest(http.MethodGet, "/local/maps/42", nil)
	occupancyReq.RemoteAddr = "127.0.0.1:12345"
	occupancyRec := httptest.NewRecorder()
	mux.ServeHTTP(occupancyRec, occupancyReq)
	if occupancyRec.Code != http.StatusOK {
		t.Fatalf("expected occupancy endpoint status %d, got %d", http.StatusOK, occupancyRec.Code)
	}
	if occupancy.calls != 1 || occupancy.lastMapIndex != 42 || spawnGroups.calls != 0 {
		t.Fatalf("expected only occupancy lookup for /local/maps/42, got occupancy=%d map=%d spawn=%d", occupancy.calls, occupancy.lastMapIndex, spawnGroups.calls)
	}

	spawnReq := httptest.NewRequest(http.MethodGet, "/local/maps/42/spawn-groups", nil)
	spawnReq.RemoteAddr = "127.0.0.1:12345"
	spawnRec := httptest.NewRecorder()
	mux.ServeHTTP(spawnRec, spawnReq)
	if spawnRec.Code != http.StatusOK {
		t.Fatalf("expected map spawn-groups endpoint status %d, got %d", http.StatusOK, spawnRec.Code)
	}
	if occupancy.calls != 1 || spawnGroups.calls != 1 || spawnGroups.lastMapIndex != 42 {
		t.Fatalf("expected spawn-group lookup after occupancy, got occupancy=%d spawn=%d spawn_map=%d", occupancy.calls, spawnGroups.calls, spawnGroups.lastMapIndex)
	}
}

func TestLocalMapOccupancyStaticActorRespawnsEndpointReturnsMapLocalRespawnsForLoopbackGet(t *testing.T) {
	lookup := &stubMapStaticActorRespawnsLookup{snapshots: map[uint32]any{
		42: []map[string]any{{"entity_id": uint64(99), "remaining_ms": int64(1200), "actor": map[string]any{"entity_id": uint64(99), "name": "RespawnMob", "dead": true}}},
	}}
	mux := RegisterLocalMapStaticActorRespawnsEndpoint(NewPprofMux("gamed"), lookup.MapStaticActorRespawns)

	req := httptest.NewRequest(http.MethodGet, "/local/maps/42/static-actor-respawns", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, rec.Code)
	}
	if lookup.calls != 1 || lookup.lastMapIndex != 42 {
		t.Fatalf("expected map static-actor respawn lookup for map 42 once, got calls=%d map_index=%d", lookup.calls, lookup.lastMapIndex)
	}
	if contentType := rec.Header().Get("Content-Type"); !strings.Contains(contentType, "application/json") {
		t.Fatalf("expected application/json content type, got %q", contentType)
	}
	body := rec.Body.String()
	if !strings.Contains(body, `"entity_id":99`) || !strings.Contains(body, `"remaining_ms":1200`) || !strings.Contains(body, `"dead":true`) {
		t.Fatalf("unexpected JSON response body %q", body)
	}
}

func TestLocalMapOccupancyStaticActorRespawnsEndpointRejectsInvalidMapIndex(t *testing.T) {
	lookup := &stubMapStaticActorRespawnsLookup{}
	mux := RegisterLocalMapStaticActorRespawnsEndpoint(NewPprofMux("gamed"), lookup.MapStaticActorRespawns)

	req := httptest.NewRequest(http.MethodGet, "/local/maps/not-a-map/static-actor-respawns", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected status %d, got %d", http.StatusBadRequest, rec.Code)
	}
	if lookup.calls != 0 {
		t.Fatalf("expected map static-actor respawn lookup not to be called, got %d calls", lookup.calls)
	}
}

func TestLocalMapOccupancyStaticActorRespawnsEndpointRejectsNonLoopbackRemoteAddr(t *testing.T) {
	lookup := &stubMapStaticActorRespawnsLookup{}
	mux := RegisterLocalMapStaticActorRespawnsEndpoint(NewPprofMux("gamed"), lookup.MapStaticActorRespawns)

	req := httptest.NewRequest(http.MethodGet, "/local/maps/42/static-actor-respawns", nil)
	req.RemoteAddr = "198.51.100.10:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected status %d, got %d", http.StatusForbidden, rec.Code)
	}
	if lookup.calls != 0 {
		t.Fatalf("expected map static-actor respawn lookup not to be called, got %d calls", lookup.calls)
	}
}

func TestLocalMapOccupancyStaticActorRespawnsEndpointRejectsWrongMethod(t *testing.T) {
	lookup := &stubMapStaticActorRespawnsLookup{}
	mux := RegisterLocalMapStaticActorRespawnsEndpoint(NewPprofMux("gamed"), lookup.MapStaticActorRespawns)

	req := httptest.NewRequest(http.MethodPost, "/local/maps/42/static-actor-respawns", strings.NewReader("ignored"))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected status %d, got %d", http.StatusMethodNotAllowed, rec.Code)
	}
	if lookup.calls != 0 {
		t.Fatalf("expected map static-actor respawn lookup not to be called, got %d calls", lookup.calls)
	}
}

func TestLocalMapOccupancyStaticActorRespawnsEndpointReturnsNotFoundForMissingMap(t *testing.T) {
	lookup := &stubMapStaticActorRespawnsLookup{snapshots: map[uint32]any{}}
	mux := RegisterLocalMapStaticActorRespawnsEndpoint(NewPprofMux("gamed"), lookup.MapStaticActorRespawns)

	req := httptest.NewRequest(http.MethodGet, "/local/maps/42/static-actor-respawns", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected status %d, got %d", http.StatusNotFound, rec.Code)
	}
	if lookup.calls != 1 || lookup.lastMapIndex != 42 {
		t.Fatalf("expected map static-actor respawn lookup for map 42 once, got calls=%d map_index=%d", lookup.calls, lookup.lastMapIndex)
	}
}

func TestLocalMapOccupancyMapStaticActorRespawnsAndSpawnGroupsEndpointsCoexist(t *testing.T) {
	occupancy := &stubMapOccupancyLookup{snapshots: map[uint32]any{42: map[string]any{"map_index": uint32(42), "character_count": 1}}}
	spawnGroups := &stubMapSpawnGroupsLookup{snapshots: map[uint32]any{42: []map[string]any{{"entity_id": uint64(88), "spawn_group_ref": "practice.map_mob"}}}}
	respawns := &stubMapStaticActorRespawnsLookup{snapshots: map[uint32]any{42: []map[string]any{{"entity_id": uint64(99), "remaining_ms": int64(1200)}}}}
	mux := RegisterLocalMapOccupancyEndpoint(NewPprofMux("gamed"), occupancy.MapOccupancy)
	mux = RegisterLocalMapSpawnGroupsEndpoint(mux, spawnGroups.MapSpawnGroups)
	mux = RegisterLocalMapStaticActorRespawnsEndpoint(mux, respawns.MapStaticActorRespawns)

	occupancyReq := httptest.NewRequest(http.MethodGet, "/local/maps/42", nil)
	occupancyReq.RemoteAddr = "127.0.0.1:12345"
	occupancyRec := httptest.NewRecorder()
	mux.ServeHTTP(occupancyRec, occupancyReq)
	if occupancyRec.Code != http.StatusOK {
		t.Fatalf("expected occupancy endpoint status %d, got %d", http.StatusOK, occupancyRec.Code)
	}
	if occupancy.calls != 1 || spawnGroups.calls != 0 || respawns.calls != 0 {
		t.Fatalf("expected only occupancy lookup for /local/maps/42, got occupancy=%d spawn=%d respawn=%d", occupancy.calls, spawnGroups.calls, respawns.calls)
	}

	respawnReq := httptest.NewRequest(http.MethodGet, "/local/maps/42/static-actor-respawns", nil)
	respawnReq.RemoteAddr = "127.0.0.1:12345"
	respawnRec := httptest.NewRecorder()
	mux.ServeHTTP(respawnRec, respawnReq)
	if respawnRec.Code != http.StatusOK {
		t.Fatalf("expected map static-actor-respawns endpoint status %d, got %d", http.StatusOK, respawnRec.Code)
	}
	if occupancy.calls != 1 || spawnGroups.calls != 0 || respawns.calls != 1 || respawns.lastMapIndex != 42 {
		t.Fatalf("expected respawn lookup after occupancy, got occupancy=%d spawn=%d respawn=%d respawn_map=%d", occupancy.calls, spawnGroups.calls, respawns.calls, respawns.lastMapIndex)
	}

	spawnReq := httptest.NewRequest(http.MethodGet, "/local/maps/42/spawn-groups", nil)
	spawnReq.RemoteAddr = "127.0.0.1:12345"
	spawnRec := httptest.NewRecorder()
	mux.ServeHTTP(spawnRec, spawnReq)
	if spawnRec.Code != http.StatusOK {
		t.Fatalf("expected map spawn-groups endpoint status %d, got %d", http.StatusOK, spawnRec.Code)
	}
	if occupancy.calls != 1 || spawnGroups.calls != 1 || spawnGroups.lastMapIndex != 42 || respawns.calls != 1 {
		t.Fatalf("expected spawn lookup after respawn, got occupancy=%d spawn=%d spawn_map=%d respawn=%d", occupancy.calls, spawnGroups.calls, spawnGroups.lastMapIndex, respawns.calls)
	}
}

func TestLocalMapOccupancyCombatTargetsEndpointReturnsMapLocalTargetsForLoopbackGet(t *testing.T) {
	lookup := &stubMapCombatTargetsLookup{snapshots: map[uint32]any{
		42: []map[string]any{{"subject_entity_id": uint64(17), "subject": map[string]any{"name": "MkmkSura", "map_index": uint32(42)}, "target_vid": uint32(99), "hp_percent": uint8(80), "actor": map[string]any{"entity_id": uint64(99), "name": "PracticeMob", "map_index": uint32(42)}}},
	}}
	mux := RegisterLocalMapCombatTargetsEndpoint(NewPprofMux("gamed"), lookup.MapCombatTargets)

	req := httptest.NewRequest(http.MethodGet, "/local/maps/42/combat-targets", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, rec.Code)
	}
	if lookup.calls != 1 || lookup.lastMapIndex != 42 {
		t.Fatalf("expected map combat-target lookup for map 42 once, got calls=%d map_index=%d", lookup.calls, lookup.lastMapIndex)
	}
	if contentType := rec.Header().Get("Content-Type"); !strings.Contains(contentType, "application/json") {
		t.Fatalf("expected application/json content type, got %q", contentType)
	}
	body := rec.Body.String()
	if !strings.Contains(body, `"target_vid":99`) || !strings.Contains(body, `"hp_percent":80`) || !strings.Contains(body, `"name":"MkmkSura"`) || !strings.Contains(body, `"name":"PracticeMob"`) {
		t.Fatalf("unexpected JSON response body %q", body)
	}
}

func TestLocalMapOccupancyCombatTargetsEndpointRejectsInvalidMapIndex(t *testing.T) {
	lookup := &stubMapCombatTargetsLookup{}
	mux := RegisterLocalMapCombatTargetsEndpoint(NewPprofMux("gamed"), lookup.MapCombatTargets)

	req := httptest.NewRequest(http.MethodGet, "/local/maps/not-a-map/combat-targets", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected status %d, got %d", http.StatusBadRequest, rec.Code)
	}
	if lookup.calls != 0 {
		t.Fatalf("expected map combat-target lookup not to be called, got %d calls", lookup.calls)
	}
}

func TestLocalMapOccupancyCombatTargetsEndpointRejectsNonLoopbackRemoteAddr(t *testing.T) {
	lookup := &stubMapCombatTargetsLookup{}
	mux := RegisterLocalMapCombatTargetsEndpoint(NewPprofMux("gamed"), lookup.MapCombatTargets)

	req := httptest.NewRequest(http.MethodGet, "/local/maps/42/combat-targets", nil)
	req.RemoteAddr = "198.51.100.10:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected status %d, got %d", http.StatusForbidden, rec.Code)
	}
	if lookup.calls != 0 {
		t.Fatalf("expected map combat-target lookup not to be called, got %d calls", lookup.calls)
	}
}

func TestLocalMapOccupancyCombatTargetsEndpointRejectsWrongMethod(t *testing.T) {
	lookup := &stubMapCombatTargetsLookup{}
	mux := RegisterLocalMapCombatTargetsEndpoint(NewPprofMux("gamed"), lookup.MapCombatTargets)

	req := httptest.NewRequest(http.MethodPost, "/local/maps/42/combat-targets", strings.NewReader("ignored"))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected status %d, got %d", http.StatusMethodNotAllowed, rec.Code)
	}
	if lookup.calls != 0 {
		t.Fatalf("expected map combat-target lookup not to be called, got %d calls", lookup.calls)
	}
}

func TestLocalMapOccupancyCombatTargetsEndpointReturnsNotFoundForMissingMap(t *testing.T) {
	lookup := &stubMapCombatTargetsLookup{snapshots: map[uint32]any{}}
	mux := RegisterLocalMapCombatTargetsEndpoint(NewPprofMux("gamed"), lookup.MapCombatTargets)

	req := httptest.NewRequest(http.MethodGet, "/local/maps/42/combat-targets", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected status %d, got %d", http.StatusNotFound, rec.Code)
	}
	if lookup.calls != 1 || lookup.lastMapIndex != 42 {
		t.Fatalf("expected map combat-target lookup for map 42 once, got calls=%d map_index=%d", lookup.calls, lookup.lastMapIndex)
	}
}

func TestLocalMapOccupancyMapCombatTargetsAndSpawnLifecycleEndpointsCoexist(t *testing.T) {
	occupancy := &stubMapOccupancyLookup{snapshots: map[uint32]any{42: map[string]any{"map_index": uint32(42), "character_count": 1}}}
	spawnGroups := &stubMapSpawnGroupsLookup{snapshots: map[uint32]any{42: []map[string]any{{"entity_id": uint64(88), "spawn_group_ref": "practice.map_mob"}}}}
	leashes := &stubMapSpawnGroupLeashesLookup{snapshots: map[uint32]any{42: []map[string]any{{"actor": map[string]any{"entity_id": uint64(88), "spawn_group_ref": "practice.map_mob"}, "status": "at_home"}}}}
	respawns := &stubMapStaticActorRespawnsLookup{snapshots: map[uint32]any{42: []map[string]any{{"entity_id": uint64(99), "remaining_ms": int64(1200)}}}}
	combatTargets := &stubMapCombatTargetsLookup{snapshots: map[uint32]any{42: []map[string]any{{"target_vid": uint32(99), "hp_percent": uint8(80)}}}}
	returnSteps := &stubMapSpawnGroupReturnStepsLookup{snapshots: map[uint32]any{42: []map[string]any{{"entity_id": uint64(88), "remaining_ms": int64(1000)}}}}
	mux := RegisterLocalMapOccupancyEndpoint(NewPprofMux("gamed"), occupancy.MapOccupancy)
	mux = RegisterLocalMapSpawnGroupsEndpoint(mux, spawnGroups.MapSpawnGroups)
	mux = RegisterLocalMapSpawnGroupLeashesEndpoint(mux, leashes.MapSpawnGroupLeashes)
	mux = RegisterLocalMapStaticActorRespawnsEndpoint(mux, respawns.MapStaticActorRespawns)
	mux = RegisterLocalMapCombatTargetsEndpoint(mux, combatTargets.MapCombatTargets)
	mux = RegisterLocalMapSpawnGroupReturnStepsEndpoint(mux, returnSteps.MapSpawnGroupReturnSteps)

	occupancyReq := httptest.NewRequest(http.MethodGet, "/local/maps/42", nil)
	occupancyReq.RemoteAddr = "127.0.0.1:12345"
	occupancyRec := httptest.NewRecorder()
	mux.ServeHTTP(occupancyRec, occupancyReq)
	if occupancyRec.Code != http.StatusOK {
		t.Fatalf("expected occupancy endpoint status %d, got %d", http.StatusOK, occupancyRec.Code)
	}
	if occupancy.calls != 1 || spawnGroups.calls != 0 || leashes.calls != 0 || respawns.calls != 0 || combatTargets.calls != 0 || returnSteps.calls != 0 {
		t.Fatalf("expected only occupancy lookup for /local/maps/42, got occupancy=%d spawn=%d leash=%d respawn=%d combat=%d return=%d", occupancy.calls, spawnGroups.calls, leashes.calls, respawns.calls, combatTargets.calls, returnSteps.calls)
	}

	combatReq := httptest.NewRequest(http.MethodGet, "/local/maps/42/combat-targets", nil)
	combatReq.RemoteAddr = "127.0.0.1:12345"
	combatRec := httptest.NewRecorder()
	mux.ServeHTTP(combatRec, combatReq)
	if combatRec.Code != http.StatusOK {
		t.Fatalf("expected map combat-targets endpoint status %d, got %d", http.StatusOK, combatRec.Code)
	}
	if occupancy.calls != 1 || spawnGroups.calls != 0 || leashes.calls != 0 || respawns.calls != 0 || combatTargets.calls != 1 || combatTargets.lastMapIndex != 42 || returnSteps.calls != 0 {
		t.Fatalf("expected combat-target lookup after occupancy, got occupancy=%d spawn=%d leash=%d respawn=%d combat=%d combat_map=%d return=%d", occupancy.calls, spawnGroups.calls, leashes.calls, respawns.calls, combatTargets.calls, combatTargets.lastMapIndex, returnSteps.calls)
	}

	respawnReq := httptest.NewRequest(http.MethodGet, "/local/maps/42/static-actor-respawns", nil)
	respawnReq.RemoteAddr = "127.0.0.1:12345"
	respawnRec := httptest.NewRecorder()
	mux.ServeHTTP(respawnRec, respawnReq)
	if respawnRec.Code != http.StatusOK {
		t.Fatalf("expected map static-actor-respawns endpoint status %d, got %d", http.StatusOK, respawnRec.Code)
	}
	if occupancy.calls != 1 || spawnGroups.calls != 0 || leashes.calls != 0 || respawns.calls != 1 || respawns.lastMapIndex != 42 || combatTargets.calls != 1 || returnSteps.calls != 0 {
		t.Fatalf("expected respawn lookup after combat-target, got occupancy=%d spawn=%d leash=%d respawn=%d respawn_map=%d combat=%d return=%d", occupancy.calls, spawnGroups.calls, leashes.calls, respawns.calls, respawns.lastMapIndex, combatTargets.calls, returnSteps.calls)
	}

	leashReq := httptest.NewRequest(http.MethodGet, "/local/maps/42/spawn-group-leashes?radius=400", nil)
	leashReq.RemoteAddr = "127.0.0.1:12345"
	leashRec := httptest.NewRecorder()
	mux.ServeHTTP(leashRec, leashReq)
	if leashRec.Code != http.StatusOK {
		t.Fatalf("expected map spawn-group-leashes endpoint status %d, got %d", http.StatusOK, leashRec.Code)
	}
	if occupancy.calls != 1 || spawnGroups.calls != 0 || leashes.calls != 1 || leashes.lastMapIndex != 42 || leashes.lastRadius != 400 || respawns.calls != 1 || combatTargets.calls != 1 || returnSteps.calls != 0 {
		t.Fatalf("expected leash lookup after respawn, got occupancy=%d spawn=%d leash=%d leash_map=%d leash_radius=%d respawn=%d combat=%d return=%d", occupancy.calls, spawnGroups.calls, leashes.calls, leashes.lastMapIndex, leashes.lastRadius, respawns.calls, combatTargets.calls, returnSteps.calls)
	}

	returnReq := httptest.NewRequest(http.MethodGet, "/local/maps/42/spawn-group-return-steps", nil)
	returnReq.RemoteAddr = "127.0.0.1:12345"
	returnRec := httptest.NewRecorder()
	mux.ServeHTTP(returnRec, returnReq)
	if returnRec.Code != http.StatusOK {
		t.Fatalf("expected map spawn-group-return-steps endpoint status %d, got %d", http.StatusOK, returnRec.Code)
	}
	if occupancy.calls != 1 || spawnGroups.calls != 0 || leashes.calls != 1 || respawns.calls != 1 || combatTargets.calls != 1 || returnSteps.calls != 1 || returnSteps.lastMapIndex != 42 {
		t.Fatalf("expected return-step lookup after respawn, got occupancy=%d spawn=%d leash=%d respawn=%d combat=%d return=%d return_map=%d", occupancy.calls, spawnGroups.calls, leashes.calls, respawns.calls, combatTargets.calls, returnSteps.calls, returnSteps.lastMapIndex)
	}

	spawnReq := httptest.NewRequest(http.MethodGet, "/local/maps/42/spawn-groups", nil)
	spawnReq.RemoteAddr = "127.0.0.1:12345"
	spawnRec := httptest.NewRecorder()
	mux.ServeHTTP(spawnRec, spawnReq)
	if spawnRec.Code != http.StatusOK {
		t.Fatalf("expected map spawn-groups endpoint status %d, got %d", http.StatusOK, spawnRec.Code)
	}
	if occupancy.calls != 1 || spawnGroups.calls != 1 || spawnGroups.lastMapIndex != 42 || leashes.calls != 1 || respawns.calls != 1 || combatTargets.calls != 1 || returnSteps.calls != 1 {
		t.Fatalf("expected spawn lookup after return-step, got occupancy=%d spawn=%d spawn_map=%d leash=%d respawn=%d combat=%d return=%d", occupancy.calls, spawnGroups.calls, spawnGroups.lastMapIndex, leashes.calls, respawns.calls, combatTargets.calls, returnSteps.calls)
	}
}

func TestLocalMapOccupancySpawnGroupReturnStepsEndpointReturnsMapLocalPendingStepsForLoopbackGet(t *testing.T) {
	lookup := &stubMapSpawnGroupReturnStepsLookup{snapshots: map[uint32]any{
		42: []map[string]any{{"entity_id": uint64(88), "remaining_ms": int64(1000), "actor": map[string]any{"entity_id": uint64(88), "spawn_group_ref": "practice.return_step"}, "step": map[string]any{"next": map[string]any{"map_index": uint32(42), "x": int32(2201)}}}},
	}}
	mux := RegisterLocalMapSpawnGroupReturnStepsEndpoint(NewPprofMux("gamed"), lookup.MapSpawnGroupReturnSteps)

	req := httptest.NewRequest(http.MethodGet, "/local/maps/42/spawn-group-return-steps", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, rec.Code)
	}
	if lookup.calls != 1 || lookup.lastMapIndex != 42 {
		t.Fatalf("expected map return-step lookup for map 42 once, got calls=%d map_index=%d", lookup.calls, lookup.lastMapIndex)
	}
	if contentType := rec.Header().Get("Content-Type"); !strings.Contains(contentType, "application/json") {
		t.Fatalf("expected application/json content type, got %q", contentType)
	}
	body := rec.Body.String()
	if !strings.Contains(body, `"entity_id":88`) || !strings.Contains(body, `"remaining_ms":1000`) || !strings.Contains(body, `"spawn_group_ref":"practice.return_step"`) || !strings.Contains(body, `"map_index":42`) {
		t.Fatalf("unexpected JSON response body %q", body)
	}
}

func TestLocalMapOccupancySpawnGroupReturnStepsEndpointRejectsInvalidMapIndex(t *testing.T) {
	lookup := &stubMapSpawnGroupReturnStepsLookup{}
	mux := RegisterLocalMapSpawnGroupReturnStepsEndpoint(NewPprofMux("gamed"), lookup.MapSpawnGroupReturnSteps)

	req := httptest.NewRequest(http.MethodGet, "/local/maps/not-a-map/spawn-group-return-steps", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected status %d, got %d", http.StatusBadRequest, rec.Code)
	}
	if lookup.calls != 0 {
		t.Fatalf("expected map return-step lookup not to be called, got %d calls", lookup.calls)
	}
}

func TestLocalMapOccupancySpawnGroupReturnStepsEndpointRejectsNonLoopbackRemoteAddr(t *testing.T) {
	lookup := &stubMapSpawnGroupReturnStepsLookup{}
	mux := RegisterLocalMapSpawnGroupReturnStepsEndpoint(NewPprofMux("gamed"), lookup.MapSpawnGroupReturnSteps)

	req := httptest.NewRequest(http.MethodGet, "/local/maps/42/spawn-group-return-steps", nil)
	req.RemoteAddr = "198.51.100.10:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected status %d, got %d", http.StatusForbidden, rec.Code)
	}
	if lookup.calls != 0 {
		t.Fatalf("expected map return-step lookup not to be called, got %d calls", lookup.calls)
	}
}

func TestLocalMapOccupancySpawnGroupReturnStepsEndpointRejectsWrongMethod(t *testing.T) {
	lookup := &stubMapSpawnGroupReturnStepsLookup{}
	mux := RegisterLocalMapSpawnGroupReturnStepsEndpoint(NewPprofMux("gamed"), lookup.MapSpawnGroupReturnSteps)

	req := httptest.NewRequest(http.MethodPost, "/local/maps/42/spawn-group-return-steps", strings.NewReader("ignored"))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected status %d, got %d", http.StatusMethodNotAllowed, rec.Code)
	}
	if lookup.calls != 0 {
		t.Fatalf("expected map return-step lookup not to be called, got %d calls", lookup.calls)
	}
}

func TestLocalMapOccupancySpawnGroupReturnStepsEndpointReturnsNotFoundForMissingMap(t *testing.T) {
	lookup := &stubMapSpawnGroupReturnStepsLookup{snapshots: map[uint32]any{}}
	mux := RegisterLocalMapSpawnGroupReturnStepsEndpoint(NewPprofMux("gamed"), lookup.MapSpawnGroupReturnSteps)

	req := httptest.NewRequest(http.MethodGet, "/local/maps/42/spawn-group-return-steps", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected status %d, got %d", http.StatusNotFound, rec.Code)
	}
	if lookup.calls != 1 || lookup.lastMapIndex != 42 {
		t.Fatalf("expected map return-step lookup for map 42 once, got calls=%d map_index=%d", lookup.calls, lookup.lastMapIndex)
	}
}

func TestLocalMapOccupancySpawnGroupChaseStepsEndpointReturnsMapLocalPendingStepsForLoopbackGet(t *testing.T) {
	lookup := &stubMapSpawnGroupChaseStepsLookup{snapshots: map[uint32]any{
		42: []map[string]any{{"entity_id": uint64(55), "remaining_ms": int64(5000), "actor": map[string]any{"entity_id": uint64(55), "spawn_group_ref": "practice.chase_step"}, "step": map[string]any{"next": map[string]any{"map_index": uint32(42), "x": int32(1800)}}}},
	}}
	mux := RegisterLocalMapSpawnGroupChaseStepsEndpoint(NewPprofMux("gamed"), lookup.MapSpawnGroupChaseSteps)

	req := httptest.NewRequest(http.MethodGet, "/local/maps/42/spawn-group-chase-steps", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, rec.Code)
	}
	if lookup.calls != 1 || lookup.lastMapIndex != 42 {
		t.Fatalf("expected map chase-step lookup for map 42, got calls=%d map=%d", lookup.calls, lookup.lastMapIndex)
	}
	if contentType := rec.Header().Get("Content-Type"); !strings.Contains(contentType, "application/json") {
		t.Fatalf("expected application/json content type, got %q", contentType)
	}
	body, err := io.ReadAll(rec.Body)
	if err != nil {
		t.Fatalf("read response body: %v", err)
	}
	if !strings.Contains(string(body), `"entity_id":55`) || !strings.Contains(string(body), `"remaining_ms":5000`) || !strings.Contains(string(body), `"step"`) {
		t.Fatalf("unexpected JSON response body %q", string(body))
	}
}

func TestLocalMapOccupancySpawnGroupChaseStepsEndpointRejectsInvalidMapIndex(t *testing.T) {
	lookup := &stubMapSpawnGroupChaseStepsLookup{}
	mux := RegisterLocalMapSpawnGroupChaseStepsEndpoint(NewPprofMux("gamed"), lookup.MapSpawnGroupChaseSteps)

	req := httptest.NewRequest(http.MethodGet, "/local/maps/not-a-map/spawn-group-chase-steps", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected status %d, got %d", http.StatusBadRequest, rec.Code)
	}
	if lookup.calls != 0 {
		t.Fatalf("expected chase-step lookup not to be called for invalid map, got %d", lookup.calls)
	}
}

func TestLocalMapOccupancySpawnGroupChaseStepsEndpointRejectsNonLoopbackRemoteAddr(t *testing.T) {
	lookup := &stubMapSpawnGroupChaseStepsLookup{}
	mux := RegisterLocalMapSpawnGroupChaseStepsEndpoint(NewPprofMux("gamed"), lookup.MapSpawnGroupChaseSteps)

	req := httptest.NewRequest(http.MethodGet, "/local/maps/42/spawn-group-chase-steps", nil)
	req.RemoteAddr = "198.51.100.10:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected status %d, got %d", http.StatusForbidden, rec.Code)
	}
	if lookup.calls != 0 {
		t.Fatalf("expected chase-step lookup not to be called for non-loopback, got %d", lookup.calls)
	}
}

func TestLocalMapOccupancySpawnGroupChaseStepsEndpointRejectsWrongMethod(t *testing.T) {
	lookup := &stubMapSpawnGroupChaseStepsLookup{}
	mux := RegisterLocalMapSpawnGroupChaseStepsEndpoint(NewPprofMux("gamed"), lookup.MapSpawnGroupChaseSteps)

	req := httptest.NewRequest(http.MethodPost, "/local/maps/42/spawn-group-chase-steps", strings.NewReader("ignored"))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected status %d, got %d", http.StatusMethodNotAllowed, rec.Code)
	}
	if lookup.calls != 0 {
		t.Fatalf("expected chase-step lookup not to be called for wrong method, got %d", lookup.calls)
	}
}

func TestLocalMapOccupancySpawnGroupChaseStepsEndpointReturnsNotFoundForMissingMap(t *testing.T) {
	lookup := &stubMapSpawnGroupChaseStepsLookup{snapshots: map[uint32]any{}}
	mux := RegisterLocalMapSpawnGroupChaseStepsEndpoint(NewPprofMux("gamed"), lookup.MapSpawnGroupChaseSteps)

	req := httptest.NewRequest(http.MethodGet, "/local/maps/42/spawn-group-chase-steps", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected status %d, got %d", http.StatusNotFound, rec.Code)
	}
	if lookup.calls != 1 || lookup.lastMapIndex != 42 {
		t.Fatalf("expected map chase-step lookup for map 42 once, got calls=%d map_index=%d", lookup.calls, lookup.lastMapIndex)
	}
}

func TestLocalMapOccupancySpawnGroupHomewardStepsEndpointReturnsMapLocalPendingStepsForLoopbackGet(t *testing.T) {
	lookup := &stubMapSpawnGroupHomewardStepsLookup{snapshots: map[uint32]any{
		42: []map[string]any{{"entity_id": uint64(66), "remaining_ms": int64(1000), "actor": map[string]any{"entity_id": uint64(66), "spawn_group_ref": "practice.homeward_step"}, "step": map[string]any{"next": map[string]any{"map_index": uint32(42), "x": int32(1700)}}}},
	}}
	mux := RegisterLocalMapSpawnGroupHomewardStepsEndpoint(NewPprofMux("gamed"), lookup.MapSpawnGroupHomewardSteps)

	req := httptest.NewRequest(http.MethodGet, "/local/maps/42/spawn-group-homeward-steps", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, rec.Code)
	}
	if lookup.calls != 1 || lookup.lastMapIndex != 42 {
		t.Fatalf("expected map homeward-step lookup for map 42, got calls=%d map=%d", lookup.calls, lookup.lastMapIndex)
	}
	if contentType := rec.Header().Get("Content-Type"); !strings.Contains(contentType, "application/json") {
		t.Fatalf("expected application/json content type, got %q", contentType)
	}
	body, err := io.ReadAll(rec.Body)
	if err != nil {
		t.Fatalf("read response body: %v", err)
	}
	if !strings.Contains(string(body), `"entity_id":66`) || !strings.Contains(string(body), `"remaining_ms":1000`) || !strings.Contains(string(body), `"step"`) {
		t.Fatalf("unexpected JSON response body %q", string(body))
	}
}

func TestLocalMapOccupancySpawnGroupHomewardStepsEndpointRejectsInvalidMapIndex(t *testing.T) {
	lookup := &stubMapSpawnGroupHomewardStepsLookup{}
	mux := RegisterLocalMapSpawnGroupHomewardStepsEndpoint(NewPprofMux("gamed"), lookup.MapSpawnGroupHomewardSteps)

	req := httptest.NewRequest(http.MethodGet, "/local/maps/not-a-map/spawn-group-homeward-steps", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected status %d, got %d", http.StatusBadRequest, rec.Code)
	}
	if lookup.calls != 0 {
		t.Fatalf("expected homeward-step lookup not to be called for invalid map, got %d", lookup.calls)
	}
}

func TestLocalMapOccupancySpawnGroupHomewardStepsEndpointRejectsNonLoopbackRemoteAddr(t *testing.T) {
	lookup := &stubMapSpawnGroupHomewardStepsLookup{}
	mux := RegisterLocalMapSpawnGroupHomewardStepsEndpoint(NewPprofMux("gamed"), lookup.MapSpawnGroupHomewardSteps)

	req := httptest.NewRequest(http.MethodGet, "/local/maps/42/spawn-group-homeward-steps", nil)
	req.RemoteAddr = "198.51.100.10:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected status %d, got %d", http.StatusForbidden, rec.Code)
	}
	if lookup.calls != 0 {
		t.Fatalf("expected homeward-step lookup not to be called for non-loopback, got %d", lookup.calls)
	}
}

func TestLocalMapOccupancySpawnGroupHomewardStepsEndpointRejectsWrongMethod(t *testing.T) {
	lookup := &stubMapSpawnGroupHomewardStepsLookup{}
	mux := RegisterLocalMapSpawnGroupHomewardStepsEndpoint(NewPprofMux("gamed"), lookup.MapSpawnGroupHomewardSteps)

	req := httptest.NewRequest(http.MethodPost, "/local/maps/42/spawn-group-homeward-steps", strings.NewReader("ignored"))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected status %d, got %d", http.StatusMethodNotAllowed, rec.Code)
	}
	if lookup.calls != 0 {
		t.Fatalf("expected homeward-step lookup not to be called for wrong method, got %d", lookup.calls)
	}
}

func TestLocalMapOccupancySpawnGroupHomewardStepsEndpointReturnsNotFoundForMissingMap(t *testing.T) {
	lookup := &stubMapSpawnGroupHomewardStepsLookup{snapshots: map[uint32]any{}}
	mux := RegisterLocalMapSpawnGroupHomewardStepsEndpoint(NewPprofMux("gamed"), lookup.MapSpawnGroupHomewardSteps)

	req := httptest.NewRequest(http.MethodGet, "/local/maps/42/spawn-group-homeward-steps", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected status %d, got %d", http.StatusNotFound, rec.Code)
	}
	if lookup.calls != 1 || lookup.lastMapIndex != 42 {
		t.Fatalf("expected map homeward-step lookup for map 42 once, got calls=%d map_index=%d", lookup.calls, lookup.lastMapIndex)
	}
}

func TestLocalMapOccupancyEndpointRejectsNonLoopbackRemoteAddr(t *testing.T) {
	lookup := &stubMapOccupancyLookup{}
	mux := RegisterLocalMapOccupancyEndpoint(NewPprofMux("gamed"), lookup.MapOccupancy)

	req := httptest.NewRequest(http.MethodGet, "/local/maps/42", nil)
	req.RemoteAddr = "198.51.100.10:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected status %d, got %d", http.StatusForbidden, rec.Code)
	}
	if lookup.calls != 0 {
		t.Fatalf("expected map occupancy lookup not to be called, got %d calls", lookup.calls)
	}
}

func TestLocalMapOccupancyEndpointRejectsInvalidMapIndex(t *testing.T) {
	lookup := &stubMapOccupancyLookup{}
	mux := RegisterLocalMapOccupancyEndpoint(NewPprofMux("gamed"), lookup.MapOccupancy)

	req := httptest.NewRequest(http.MethodGet, "/local/maps/not-a-map", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected status %d, got %d", http.StatusBadRequest, rec.Code)
	}
	if lookup.calls != 0 {
		t.Fatalf("expected map occupancy lookup not to be called, got %d calls", lookup.calls)
	}
}

func TestLocalMapOccupancyEndpointReturnsNotFoundForMissingMap(t *testing.T) {
	lookup := &stubMapOccupancyLookup{snapshots: map[uint32]any{}}
	mux := RegisterLocalMapOccupancyEndpoint(NewPprofMux("gamed"), lookup.MapOccupancy)

	req := httptest.NewRequest(http.MethodGet, "/local/maps/42", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected status %d, got %d", http.StatusNotFound, rec.Code)
	}
	if lookup.calls != 1 || lookup.lastMapIndex != 42 {
		t.Fatalf("expected map occupancy lookup for map 42 once, got calls=%d map_index=%d", lookup.calls, lookup.lastMapIndex)
	}
}

func TestLocalMapOccupancyEndpointRejectsWrongMethod(t *testing.T) {
	lookup := &stubMapOccupancyLookup{}
	mux := RegisterLocalMapOccupancyEndpoint(NewPprofMux("gamed"), lookup.MapOccupancy)

	req := httptest.NewRequest(http.MethodPost, "/local/maps/42", strings.NewReader("ignored"))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected status %d, got %d", http.StatusMethodNotAllowed, rec.Code)
	}
	if lookup.calls != 0 {
		t.Fatalf("expected map occupancy lookup not to be called, got %d calls", lookup.calls)
	}
}

func TestLocalShardDiscoverySnapshot(t *testing.T) {
	calls := 0
	channel := uint8(7)
	mux := RegisterLocalRuntimeConfigEndpoint(NewPprofMux("gamed"), func() any {
		calls++
		return struct {
			LocalChannelID uint8  `json:"local_channel_id"`
			Secret         string `json:"secret"`
		}{channel, "not exposed"}
	})
	request := func(method, addr string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, "/local/shard-discovery", nil)
		req.RemoteAddr = addr
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec
	}
	for _, addr := range []string{"127.0.0.1:1234", "[::1]:1234"} {
		rec := request(http.MethodGet, addr)
		if rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != `{"local_channel_id":7}` || !strings.HasPrefix(rec.Header().Get("Content-Type"), "application/json") {
			t.Fatalf("snapshot: %d %q %q", rec.Code, rec.Body.String(), rec.Header().Get("Content-Type"))
		}
	}
	before := calls
	if got := request(http.MethodGet, "192.0.2.1:1234").Code; got != http.StatusForbidden {
		t.Fatalf("remote status %d", got)
	}
	if got := request(http.MethodPost, "127.0.0.1:1234").Code; got != http.StatusMethodNotAllowed {
		t.Fatalf("method status %d", got)
	}
	if calls != before {
		t.Fatal("rejected request called snapshotter")
	}
	channel = 0
	rec := request(http.MethodGet, "127.0.0.1:1234")
	if rec.Code != http.StatusServiceUnavailable || strings.Contains(rec.Body.String(), "local_channel_id") {
		t.Fatalf("missing channel: %d %q", rec.Code, rec.Body.String())
	}
}

func TestLocalShardDiscoveryInvalidSnapshotFailsClosed(t *testing.T) {
	for _, snapshot := range []any{nil, map[string]any{}, map[string]any{"local_channel_id": -1}, map[string]any{"local_channel_id": 256}, make(chan int)} {
		mux := RegisterLocalRuntimeConfigEndpoint(NewPprofMux("gamed"), func() any { return snapshot })
		req := httptest.NewRequest(http.MethodGet, "/local/shard-discovery", nil)
		req.RemoteAddr = "127.0.0.1:1000"
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusServiceUnavailable {
			t.Fatalf("snapshot %v: status %d", snapshot, rec.Code)
		}
	}
}

func TestLocalRuntimeConfigEndpointReturnsJSONSnapshotForLoopbackGet(t *testing.T) {
	snapshotter := &stubRuntimeConfigSnapshotter{snapshot: map[string]any{"local_channel_id": 1, "visibility_mode": "radius", "visibility_radius": int32(400), "visibility_sector_size": int32(200), "persistence": map[string]any{"account_store_dir": "/state/accounts", "login_ticket_store_dir": "/state/tickets"}}}
	mux := RegisterLocalRuntimeConfigEndpoint(NewPprofMux("gamed"), snapshotter.RuntimeConfig)

	req := httptest.NewRequest(http.MethodGet, "/local/runtime-config", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, rec.Code)
	}
	if snapshotter.calls != 1 {
		t.Fatalf("expected runtime config snapshotter to be called once, got %d calls", snapshotter.calls)
	}
	if contentType := rec.Header().Get("Content-Type"); !strings.Contains(contentType, "application/json") {
		t.Fatalf("expected application/json content type, got %q", contentType)
	}
	body, err := io.ReadAll(rec.Body)
	if err != nil {
		t.Fatalf("read response body: %v", err)
	}
	if !strings.Contains(string(body), `"local_channel_id":1`) || !strings.Contains(string(body), `"visibility_mode":"radius"`) || !strings.Contains(string(body), `"visibility_radius":400`) || !strings.Contains(string(body), `"visibility_sector_size":200`) || !strings.Contains(string(body), `"account_store_dir":"/state/accounts"`) || !strings.Contains(string(body), `"login_ticket_store_dir":"/state/tickets"`) {
		t.Fatalf("unexpected JSON response body %q", string(body))
	}
}

func TestLocalRuntimeConfigEndpointRejectsNonLoopbackRemoteAddr(t *testing.T) {
	snapshotter := &stubRuntimeConfigSnapshotter{}
	mux := RegisterLocalRuntimeConfigEndpoint(NewPprofMux("gamed"), snapshotter.RuntimeConfig)

	req := httptest.NewRequest(http.MethodGet, "/local/runtime-config", nil)
	req.RemoteAddr = "198.51.100.10:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected status %d, got %d", http.StatusForbidden, rec.Code)
	}
	if snapshotter.calls != 0 {
		t.Fatalf("expected runtime config snapshotter not to be called, got %d calls", snapshotter.calls)
	}
}

func TestLocalRuntimeConfigEndpointRejectsWrongMethod(t *testing.T) {
	snapshotter := &stubRuntimeConfigSnapshotter{}
	mux := RegisterLocalRuntimeConfigEndpoint(NewPprofMux("gamed"), snapshotter.RuntimeConfig)

	req := httptest.NewRequest(http.MethodPost, "/local/runtime-config", strings.NewReader("ignored"))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected status %d, got %d", http.StatusMethodNotAllowed, rec.Code)
	}
	if snapshotter.calls != 0 {
		t.Fatalf("expected runtime config snapshotter not to be called, got %d calls", snapshotter.calls)
	}
}

func TestLocalPersistenceStatusEndpointReturnsJSONSnapshotForLoopbackGet(t *testing.T) {
	snapshotter := &stubPersistenceStatusSnapshotter{snapshot: map[string]any{
		"ok":                            true,
		"live_selected_character_count": 1,
		"account_store": map[string]any{
			"path":                             "/state/accounts",
			"valid":                            true,
			"summary":                          map[string]any{"account_count": 1, "character_count": 2, "empty_character_slot_count": 1, "logins": []string{"mkmk"}},
			"restore_blocked_by_live_sessions": true,
			"backup_manifest": map[string]any{
				"present":             true,
				"path":                "/state/accounts/account-backup-manifest.json",
				"format":              "go-metin2-account-backup-v1",
				"file_count":          1,
				"snapshot_size_bytes": 128,
				"manifest_size_bytes": 256,
				"manifest_sha256":     "abc123",
			},
		},
		"login_ticket_store": map[string]any{
			"path":    "/state/tickets",
			"valid":   true,
			"summary": map[string]any{"ticket_count": 1, "logins": []string{"mkmk"}, "login_keys": []uint32{0x01020304}},
		},
		"item_template_store": map[string]any{
			"path":                             "/state/item-templates.json",
			"valid":                            true,
			"summary":                          map[string]any{"template_count": 1, "vnums": []uint32{27001}},
			"restore_blocked_by_live_sessions": true,
			"backup_manifest": map[string]any{
				"present":             true,
				"path":                "/state/item-template-backup-manifest.json",
				"format":              "go-metin2-item-template-backup-v1",
				"file_count":          1,
				"snapshot_size_bytes": 64,
				"manifest_size_bytes": 192,
				"manifest_sha256":     "def456",
			},
		},
		"static_actor_store": map[string]any{
			"path":    "/state/static-actors.json",
			"valid":   true,
			"summary": map[string]any{"actor_count": 1, "actor_ids": []uint64{7}, "actor_names": []string{"TrainingDummy"}},
		},
		"interaction_store": map[string]any{
			"path":    "/state/interaction-definitions.json",
			"valid":   true,
			"summary": map[string]any{"definition_count": 1, "definition_keys": []string{"info:lore:alchemist"}},
		},
	}}
	mux := RegisterLocalPersistenceStatusEndpoint(NewPprofMux("gamed"), snapshotter.PersistenceStatus)

	req := httptest.NewRequest(http.MethodGet, "/local/persistence/status", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, rec.Code)
	}
	if snapshotter.calls != 1 {
		t.Fatalf("expected persistence status snapshotter to be called once, got %d calls", snapshotter.calls)
	}
	if contentType := rec.Header().Get("Content-Type"); !strings.Contains(contentType, "application/json") {
		t.Fatalf("expected application/json content type, got %q", contentType)
	}
	body := rec.Body.String()
	for _, want := range []string{`"ok":true`, `"live_selected_character_count":1`, `"account_store"`, `"path":"/state/accounts"`, `"valid":true`, `"account_count":1`, `"character_count":2`, `"empty_character_slot_count":1`, `"restore_blocked_by_live_sessions":true`, `"backup_manifest":{"file_count":1,"format":"go-metin2-account-backup-v1","manifest_sha256":"abc123","manifest_size_bytes":256,"path":"/state/accounts/account-backup-manifest.json","present":true,"snapshot_size_bytes":128}`, `"login_ticket_store"`, `"ticket_count":1`, `"login_keys":[16909060]`, `"item_template_store"`, `"template_count":1`, `"vnums":[27001]`, `"backup_manifest":{"file_count":1,"format":"go-metin2-item-template-backup-v1","manifest_sha256":"def456","manifest_size_bytes":192,"path":"/state/item-template-backup-manifest.json","present":true,"snapshot_size_bytes":64}`, `"static_actor_store"`, `"actor_count":1`, `"actor_ids":[7]`, `"interaction_store"`, `"definition_count":1`, `"definition_keys":["info:lore:alchemist"]`} {
		if !strings.Contains(body, want) {
			t.Fatalf("expected response body to contain %s, got %s", want, body)
		}
	}
}

func TestLocalPersistenceStatusEndpointRejectsNonLoopbackRemoteAddr(t *testing.T) {
	snapshotter := &stubPersistenceStatusSnapshotter{}
	mux := RegisterLocalPersistenceStatusEndpoint(NewPprofMux("gamed"), snapshotter.PersistenceStatus)

	req := httptest.NewRequest(http.MethodGet, "/local/persistence/status", nil)
	req.RemoteAddr = "198.51.100.10:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected status %d, got %d", http.StatusForbidden, rec.Code)
	}
	if snapshotter.calls != 0 {
		t.Fatalf("expected persistence status snapshotter not to be called, got %d calls", snapshotter.calls)
	}
}

func TestLocalPersistenceStatusEndpointRejectsWrongMethod(t *testing.T) {
	snapshotter := &stubPersistenceStatusSnapshotter{}
	mux := RegisterLocalPersistenceStatusEndpoint(NewPprofMux("gamed"), snapshotter.PersistenceStatus)

	req := httptest.NewRequest(http.MethodPost, "/local/persistence/status", strings.NewReader("ignored"))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected status %d, got %d", http.StatusMethodNotAllowed, rec.Code)
	}
	if snapshotter.calls != 0 {
		t.Fatalf("expected persistence status snapshotter not to be called, got %d calls", snapshotter.calls)
	}
}

func TestLocalStaticActorRespawnsEndpointReturnsJSONSnapshotsForLoopbackGet(t *testing.T) {
	snapshotter := &stubListSnapshotter{snapshots: []map[string]any{{"entity_id": uint64(33), "ready_at": "2026-07-25T12:00:00Z", "remaining_ms": int64(1200), "actor": map[string]any{"entity_id": uint64(33), "name": "RespawnMob", "dead": true}}}}
	mux := RegisterLocalStaticActorRespawnsEndpoint(NewPprofMux("gamed"), snapshotter.Snapshot)

	req := httptest.NewRequest(http.MethodGet, "/local/static-actor-respawns", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, rec.Code)
	}
	if snapshotter.calls != 1 {
		t.Fatalf("expected static-actor respawns snapshotter call, got %d calls", snapshotter.calls)
	}
	if contentType := rec.Header().Get("Content-Type"); !strings.Contains(contentType, "application/json") {
		t.Fatalf("expected application/json content type, got %q", contentType)
	}
	body, err := io.ReadAll(rec.Body)
	if err != nil {
		t.Fatalf("read response body: %v", err)
	}
	if !strings.Contains(string(body), `"entity_id":33`) || !strings.Contains(string(body), `"remaining_ms":1200`) || !strings.Contains(string(body), `"actor"`) || !strings.Contains(string(body), `"dead":true`) {
		t.Fatalf("unexpected JSON response body %q", string(body))
	}
}

func TestLocalStaticActorRespawnsEndpointRejectsNonLoopbackRemoteAddr(t *testing.T) {
	snapshotter := &stubListSnapshotter{}
	mux := RegisterLocalStaticActorRespawnsEndpoint(NewPprofMux("gamed"), snapshotter.Snapshot)

	req := httptest.NewRequest(http.MethodGet, "/local/static-actor-respawns", nil)
	req.RemoteAddr = "198.51.100.10:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected status %d, got %d", http.StatusForbidden, rec.Code)
	}
	if snapshotter.calls != 0 {
		t.Fatalf("expected static-actor respawns snapshotter not to be called, got %d calls", snapshotter.calls)
	}
}

func TestLocalStaticActorRespawnsEndpointRejectsWrongMethod(t *testing.T) {
	snapshotter := &stubListSnapshotter{}
	mux := RegisterLocalStaticActorRespawnsEndpoint(NewPprofMux("gamed"), snapshotter.Snapshot)

	req := httptest.NewRequest(http.MethodPost, "/local/static-actor-respawns", strings.NewReader("ignored"))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected status %d, got %d", http.StatusMethodNotAllowed, rec.Code)
	}
	if snapshotter.calls != 0 {
		t.Fatalf("expected static-actor respawns snapshotter not to be called, got %d calls", snapshotter.calls)
	}
}

func TestLocalStaticActorRespawnEndpointReturnsExactSnapshotForLoopbackGet(t *testing.T) {
	snapshot := map[string]any{"entity_id": uint64(33), "ready_at": "2026-07-25T12:00:00Z", "remaining_ms": int64(1200), "actor": map[string]any{"entity_id": uint64(33), "name": "RespawnMob", "dead": true}}
	mux := RegisterLocalStaticActorRespawnEndpoint(NewPprofMux("gamed"), func(entityID uint64) (any, bool) {
		if entityID != 33 {
			return nil, false
		}
		return snapshot, true
	})

	req := httptest.NewRequest(http.MethodGet, "/local/static-actor-respawns/33", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, rec.Code)
	}
	if contentType := rec.Header().Get("Content-Type"); !strings.Contains(contentType, "application/json") {
		t.Fatalf("expected application/json content type, got %q", contentType)
	}
	body, err := io.ReadAll(rec.Body)
	if err != nil {
		t.Fatalf("read response body: %v", err)
	}
	if !strings.Contains(string(body), `"entity_id":33`) || !strings.Contains(string(body), `"remaining_ms":1200`) || !strings.Contains(string(body), `"actor"`) || !strings.Contains(string(body), `"dead":true`) {
		t.Fatalf("unexpected JSON response body %q", string(body))
	}
}

func TestLocalStaticActorRespawnEndpointRejectsInvalidEntityID(t *testing.T) {
	mux := RegisterLocalStaticActorRespawnEndpoint(NewPprofMux("gamed"), func(uint64) (any, bool) {
		t.Fatal("static-actor respawn lookup should not be called for invalid entity IDs")
		return nil, false
	})

	req := httptest.NewRequest(http.MethodGet, "/local/static-actor-respawns/not-an-id", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected status %d, got %d", http.StatusBadRequest, rec.Code)
	}
}

func TestLocalStaticActorRespawnEndpointRejectsNonLoopbackRemoteAddr(t *testing.T) {
	mux := RegisterLocalStaticActorRespawnEndpoint(NewPprofMux("gamed"), func(uint64) (any, bool) {
		t.Fatal("static-actor respawn lookup should not be called for non-loopback callers")
		return nil, false
	})

	req := httptest.NewRequest(http.MethodGet, "/local/static-actor-respawns/33", nil)
	req.RemoteAddr = "198.51.100.10:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected status %d, got %d", http.StatusForbidden, rec.Code)
	}
}

func TestLocalStaticActorRespawnEndpointRejectsWrongMethod(t *testing.T) {
	mux := RegisterLocalStaticActorRespawnEndpoint(NewPprofMux("gamed"), func(uint64) (any, bool) {
		t.Fatal("static-actor respawn lookup should not be called for wrong methods")
		return nil, false
	})

	req := httptest.NewRequest(http.MethodPost, "/local/static-actor-respawns/33", strings.NewReader("ignored"))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected status %d, got %d", http.StatusMethodNotAllowed, rec.Code)
	}
}

func TestLocalStaticActorRespawnEndpointReturnsNotFoundForMissingEntityID(t *testing.T) {
	mux := RegisterLocalStaticActorRespawnEndpoint(NewPprofMux("gamed"), func(uint64) (any, bool) {
		return nil, false
	})

	req := httptest.NewRequest(http.MethodGet, "/local/static-actor-respawns/33", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected status %d, got %d", http.StatusNotFound, rec.Code)
	}
}

func TestLocalSpawnGroupsEndpointReturnsJSONSnapshotsForLoopbackGet(t *testing.T) {
	snapshotter := &stubListSnapshotter{snapshots: []map[string]any{{"entity_id": uint64(44), "name": "Practice Wolf", "spawn_group_ref": "practice.wolf_1", "combat_profile": "practice_mob"}}}
	mux := RegisterLocalSpawnGroupsEndpoint(NewPprofMux("gamed"), snapshotter.Snapshot)

	req := httptest.NewRequest(http.MethodGet, "/local/spawn-groups", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, rec.Code)
	}
	if snapshotter.calls != 1 {
		t.Fatalf("expected spawn-groups snapshotter call, got %d calls", snapshotter.calls)
	}
	if contentType := rec.Header().Get("Content-Type"); !strings.Contains(contentType, "application/json") {
		t.Fatalf("expected application/json content type, got %q", contentType)
	}
	body, err := io.ReadAll(rec.Body)
	if err != nil {
		t.Fatalf("read response body: %v", err)
	}
	if !strings.Contains(string(body), `"entity_id":44`) || !strings.Contains(string(body), `"spawn_group_ref":"practice.wolf_1"`) || !strings.Contains(string(body), `"combat_profile":"practice_mob"`) {
		t.Fatalf("unexpected JSON response body %q", string(body))
	}
}

func TestLocalSpawnGroupsEndpointRejectsNonLoopbackRemoteAddr(t *testing.T) {
	snapshotter := &stubListSnapshotter{}
	mux := RegisterLocalSpawnGroupsEndpoint(NewPprofMux("gamed"), snapshotter.Snapshot)

	req := httptest.NewRequest(http.MethodGet, "/local/spawn-groups", nil)
	req.RemoteAddr = "198.51.100.10:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected status %d, got %d", http.StatusForbidden, rec.Code)
	}
	if snapshotter.calls != 0 {
		t.Fatalf("expected spawn-groups snapshotter not to be called, got %d calls", snapshotter.calls)
	}
}

func TestLocalSpawnGroupsEndpointRejectsWrongMethod(t *testing.T) {
	snapshotter := &stubListSnapshotter{}
	mux := RegisterLocalSpawnGroupsEndpoint(NewPprofMux("gamed"), snapshotter.Snapshot)

	req := httptest.NewRequest(http.MethodPost, "/local/spawn-groups", strings.NewReader("ignored"))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected status %d, got %d", http.StatusMethodNotAllowed, rec.Code)
	}
	if snapshotter.calls != 0 {
		t.Fatalf("expected spawn-groups snapshotter not to be called, got %d calls", snapshotter.calls)
	}
}

func TestLocalSpawnGroupEndpointReturnsExactSnapshotForLoopbackGet(t *testing.T) {
	snapshot := map[string]any{"entity_id": uint64(44), "name": "Practice Wolf", "spawn_group_ref": "practice.wolf_1", "combat_profile": "practice_mob"}
	mux := RegisterLocalSpawnGroupEndpoint(NewPprofMux("gamed"), func(entityID uint64) (any, bool) {
		if entityID != 44 {
			return nil, false
		}
		return snapshot, true
	})

	req := httptest.NewRequest(http.MethodGet, "/local/spawn-groups/44", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, rec.Code)
	}
	if contentType := rec.Header().Get("Content-Type"); !strings.Contains(contentType, "application/json") {
		t.Fatalf("expected application/json content type, got %q", contentType)
	}
	body, err := io.ReadAll(rec.Body)
	if err != nil {
		t.Fatalf("read response body: %v", err)
	}
	if !strings.Contains(string(body), `"entity_id":44`) || !strings.Contains(string(body), `"spawn_group_ref":"practice.wolf_1"`) || !strings.Contains(string(body), `"combat_profile":"practice_mob"`) {
		t.Fatalf("unexpected JSON response body %q", string(body))
	}
}

func TestLocalSpawnGroupEndpointRejectsInvalidEntityID(t *testing.T) {
	mux := RegisterLocalSpawnGroupEndpoint(NewPprofMux("gamed"), func(uint64) (any, bool) {
		t.Fatal("spawn-group lookup should not be called for invalid entity IDs")
		return nil, false
	})

	req := httptest.NewRequest(http.MethodGet, "/local/spawn-groups/not-an-id", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected status %d, got %d", http.StatusBadRequest, rec.Code)
	}
}

func TestLocalSpawnGroupEndpointRejectsNonLoopbackRemoteAddr(t *testing.T) {
	mux := RegisterLocalSpawnGroupEndpoint(NewPprofMux("gamed"), func(uint64) (any, bool) {
		t.Fatal("spawn-group lookup should not be called for non-loopback callers")
		return nil, false
	})

	req := httptest.NewRequest(http.MethodGet, "/local/spawn-groups/44", nil)
	req.RemoteAddr = "198.51.100.10:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected status %d, got %d", http.StatusForbidden, rec.Code)
	}
}

func TestLocalSpawnGroupEndpointRejectsWrongMethod(t *testing.T) {
	mux := RegisterLocalSpawnGroupEndpoint(NewPprofMux("gamed"), func(uint64) (any, bool) {
		t.Fatal("spawn-group lookup should not be called for wrong methods")
		return nil, false
	})

	req := httptest.NewRequest(http.MethodPost, "/local/spawn-groups/44", strings.NewReader("ignored"))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected status %d, got %d", http.StatusMethodNotAllowed, rec.Code)
	}
}

func TestLocalSpawnGroupEndpointReturnsNotFoundForMissingEntityID(t *testing.T) {
	mux := RegisterLocalSpawnGroupEndpoint(NewPprofMux("gamed"), func(uint64) (any, bool) {
		return nil, false
	})

	req := httptest.NewRequest(http.MethodGet, "/local/spawn-groups/44", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected status %d, got %d", http.StatusNotFound, rec.Code)
	}
}

func TestLocalSpawnGroupByRefEndpointReturnsExactSnapshotForLoopbackGet(t *testing.T) {
	snapshot := map[string]any{"entity_id": uint64(44), "name": "Practice Wolf", "spawn_group_ref": "practice.wolf_1", "combat_profile": "practice_mob"}
	mux := RegisterLocalSpawnGroupByRefEndpoint(NewPprofMux("gamed"), func(ref string) (any, bool) {
		if ref != "practice.wolf_1" {
			return nil, false
		}
		return snapshot, true
	})

	req := httptest.NewRequest(http.MethodGet, "/local/spawn-groups/by-ref/practice.wolf_1", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, rec.Code)
	}
	if contentType := rec.Header().Get("Content-Type"); !strings.Contains(contentType, "application/json") {
		t.Fatalf("expected application/json content type, got %q", contentType)
	}
	body, err := io.ReadAll(rec.Body)
	if err != nil {
		t.Fatalf("read response body: %v", err)
	}
	if !strings.Contains(string(body), `"entity_id":44`) || !strings.Contains(string(body), `"spawn_group_ref":"practice.wolf_1"`) || !strings.Contains(string(body), `"combat_profile":"practice_mob"`) {
		t.Fatalf("unexpected JSON response body %q", string(body))
	}
}

func TestLocalSpawnGroupByRefEndpointRejectsInvalidRef(t *testing.T) {
	mux := RegisterLocalSpawnGroupByRefEndpoint(NewPprofMux("gamed"), func(string) (any, bool) {
		t.Fatal("spawn-group ref lookup should not be called for invalid refs")
		return nil, false
	})

	for _, path := range []string{"/local/spawn-groups/by-ref/bad%20ref", "/local/spawn-groups/by-ref/practice.wolf_1%20"} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.RemoteAddr = "127.0.0.1:12345"
		rec := httptest.NewRecorder()

		mux.ServeHTTP(rec, req)

		if rec.Code != http.StatusBadRequest {
			t.Fatalf("expected status %d for %s, got %d", http.StatusBadRequest, path, rec.Code)
		}
	}
}

func TestLocalSpawnGroupByRefEndpointRejectsNonLoopbackRemoteAddr(t *testing.T) {
	mux := RegisterLocalSpawnGroupByRefEndpoint(NewPprofMux("gamed"), func(string) (any, bool) {
		t.Fatal("spawn-group ref lookup should not be called for non-loopback callers")
		return nil, false
	})

	req := httptest.NewRequest(http.MethodGet, "/local/spawn-groups/by-ref/practice.wolf_1", nil)
	req.RemoteAddr = "198.51.100.10:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected status %d, got %d", http.StatusForbidden, rec.Code)
	}
}

func TestLocalSpawnGroupByRefEndpointRejectsWrongMethod(t *testing.T) {
	mux := RegisterLocalSpawnGroupByRefEndpoint(NewPprofMux("gamed"), func(string) (any, bool) {
		t.Fatal("spawn-group ref lookup should not be called for wrong methods")
		return nil, false
	})

	req := httptest.NewRequest(http.MethodPost, "/local/spawn-groups/by-ref/practice.wolf_1", strings.NewReader("ignored"))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected status %d, got %d", http.StatusMethodNotAllowed, rec.Code)
	}
}

func TestLocalSpawnGroupByRefEndpointReturnsNotFoundForMissingRef(t *testing.T) {
	mux := RegisterLocalSpawnGroupByRefEndpoint(NewPprofMux("gamed"), func(string) (any, bool) {
		return nil, false
	})

	req := httptest.NewRequest(http.MethodGet, "/local/spawn-groups/by-ref/practice.missing", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected status %d, got %d", http.StatusNotFound, rec.Code)
	}
}

func TestLocalSpawnGroupByRefAndLeashRoutesCoexist(t *testing.T) {
	mux := RegisterLocalSpawnGroupLookupEndpoints(NewPprofMux("gamed"),
		func(entityID uint64) (any, bool) {
			if entityID != 44 {
				return nil, false
			}
			return map[string]any{"entity_id": entityID}, true
		},
		func(ref string) (any, bool) {
			if ref != "practice.wolf_1" {
				return nil, false
			}
			return map[string]any{"spawn_group_ref": ref}, true
		},
		func(entityID uint64, radius int32) (any, bool) {
			if entityID != 44 || radius != 400 {
				return nil, false
			}
			return map[string]any{"entity_id": entityID}, true
		},
	)
	for _, path := range []string{
		"/local/spawn-groups/44",
		"/local/spawn-groups/4%34",
		"/local/spawn-groups/by-ref/practice.wolf_1",
		"/local/spawn-groups/by-%72ef/practice.wolf_1",
		"/local/spawn-groups/44/leash?radius=400",
		"/local/spawn-groups/4%34/leash?radius=400",
		"/local/spawn-groups/44/%6ceash?radius=400",
	} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.RemoteAddr = "127.0.0.1:12345"
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Errorf("GET %s: status %d, body %q", path, rec.Code, rec.Body.String())
		}
	}
	// The former by-ref subtree also matched this leash-shaped path.
	req := httptest.NewRequest(http.MethodGet, "/local/spawn-groups/by-ref/leash?radius=400", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code == http.StatusOK {
		t.Fatalf("unexpected success for ambiguous by-ref/leash path: %q", rec.Body.String())
	}
	for _, path := range []string{
		"/local/spawn-groups/44%2Fleash?radius=400",
		"/local/spawn-groups/44/leash%2F?radius=400",
	} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.RemoteAddr = "127.0.0.1:12345"
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code == http.StatusOK {
			t.Fatalf("encoded separator %s unexpectedly reached a lookup: %q", path, rec.Body.String())
		}
	}
}

func TestLocalSpawnGroupLeashEndpointReturnsJSONSnapshotForLoopbackGet(t *testing.T) {
	snapshot := map[string]any{
		"actor":           map[string]any{"entity_id": uint64(44), "name": "Practice Wolf", "spawn_group_ref": "practice.wolf_1"},
		"home":            map[string]any{"map_index": uint32(42), "x": int32(1700), "y": int32(2800)},
		"current":         map[string]any{"map_index": uint32(42), "x": int32(2301), "y": int32(2800)},
		"radius":          int32(400),
		"status":          "return_required",
		"return_required": true,
		"return_target":   map[string]any{"map_index": uint32(42), "x": int32(1700), "y": int32(2800)},
	}
	mux := RegisterLocalSpawnGroupLeashEndpoint(NewPprofMux("gamed"), func(entityID uint64, radius int32) (any, bool) {
		if entityID != 44 || radius != 400 {
			return nil, false
		}
		return snapshot, true
	})

	req := httptest.NewRequest(http.MethodGet, "/local/spawn-groups/44/leash?radius=400", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d body %q", http.StatusOK, rec.Code, rec.Body.String())
	}
	if contentType := rec.Header().Get("Content-Type"); !strings.Contains(contentType, "application/json") {
		t.Fatalf("expected application/json content type, got %q", contentType)
	}
	body := rec.Body.String()
	for _, want := range []string{`"entity_id":44`, `"spawn_group_ref":"practice.wolf_1"`, `"status":"return_required"`, `"return_required":true`, `"return_target"`} {
		if !strings.Contains(body, want) {
			t.Fatalf("expected response body to contain %s, got %q", want, body)
		}
	}
}

func TestLocalSpawnGroupLeashEndpointRejectsInvalidRequestBeforeCallback(t *testing.T) {
	mux := RegisterLocalSpawnGroupLeashEndpoint(NewPprofMux("gamed"), func(uint64, int32) (any, bool) {
		t.Fatal("spawn-group leash lookup should not be called for invalid requests")
		return nil, false
	})

	for _, path := range []string{"/local/spawn-groups/not-an-id/leash?radius=400", "/local/spawn-groups/44/leash?radius=0", "/local/spawn-groups/44/leash?radius=-1"} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.RemoteAddr = "127.0.0.1:12345"
		rec := httptest.NewRecorder()

		mux.ServeHTTP(rec, req)

		if rec.Code != http.StatusBadRequest {
			t.Fatalf("expected status %d for %s, got %d", http.StatusBadRequest, path, rec.Code)
		}
	}
}

func TestLocalSpawnGroupLeashEndpointDefaultsOmittedRadiusToZeroOverride(t *testing.T) {
	var gotRadius int32 = -1
	mux := RegisterLocalSpawnGroupLeashEndpoint(NewPprofMux("gamed"), func(entityID uint64, radius int32) (any, bool) {
		if entityID != 44 {
			return nil, false
		}
		gotRadius = radius
		return map[string]any{"entity_id": entityID, "radius": radius, "status": "at_home"}, true
	})

	req := httptest.NewRequest(http.MethodGet, "/local/spawn-groups/44/leash", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d body %q", http.StatusOK, rec.Code, rec.Body.String())
	}
	if gotRadius != 0 {
		t.Fatalf("expected omitted radius query to pass override sentinel 0, got %d", gotRadius)
	}
}

func TestLocalSpawnGroupLeashEndpointRejectsNonLoopbackRemoteAddr(t *testing.T) {
	mux := RegisterLocalSpawnGroupLeashEndpoint(NewPprofMux("gamed"), func(uint64, int32) (any, bool) {
		t.Fatal("spawn-group leash lookup should not be called for non-loopback callers")
		return nil, false
	})

	req := httptest.NewRequest(http.MethodGet, "/local/spawn-groups/44/leash?radius=400", nil)
	req.RemoteAddr = "198.51.100.10:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected status %d, got %d", http.StatusForbidden, rec.Code)
	}
}

func TestLocalSpawnGroupLeashEndpointRejectsWrongMethod(t *testing.T) {
	mux := RegisterLocalSpawnGroupLeashEndpoint(NewPprofMux("gamed"), func(uint64, int32) (any, bool) {
		t.Fatal("spawn-group leash lookup should not be called for wrong methods")
		return nil, false
	})

	req := httptest.NewRequest(http.MethodPost, "/local/spawn-groups/44/leash?radius=400", strings.NewReader("ignored"))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected status %d, got %d", http.StatusMethodNotAllowed, rec.Code)
	}
}

func TestLocalSpawnGroupLeashEndpointReturnsNotFoundForMissingEntityID(t *testing.T) {
	mux := RegisterLocalSpawnGroupLeashEndpoint(NewPprofMux("gamed"), func(uint64, int32) (any, bool) {
		return nil, false
	})

	req := httptest.NewRequest(http.MethodGet, "/local/spawn-groups/44/leash?radius=400", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected status %d, got %d", http.StatusNotFound, rec.Code)
	}
}

func TestLocalSpawnGroupReturnStepsEndpointReturnsJSONSnapshotsForLoopbackGet(t *testing.T) {
	snapshotter := &stubListSnapshotter{snapshots: []map[string]any{{"entity_id": uint64(44), "ready_at": "2026-07-25T12:00:00Z", "remaining_ms": int64(1000), "actor": map[string]any{"entity_id": uint64(44), "spawn_group_ref": "practice.return_step"}, "step": map[string]any{"next": map[string]any{"x": int32(2201)}}}}}
	mux := RegisterLocalSpawnGroupReturnStepsEndpoint(NewPprofMux("gamed"), snapshotter.Snapshot)

	req := httptest.NewRequest(http.MethodGet, "/local/spawn-group-return-steps", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, rec.Code)
	}
	if snapshotter.calls != 1 {
		t.Fatalf("expected spawn-group return-step snapshotter call, got %d calls", snapshotter.calls)
	}
	if contentType := rec.Header().Get("Content-Type"); !strings.Contains(contentType, "application/json") {
		t.Fatalf("expected application/json content type, got %q", contentType)
	}
	body, err := io.ReadAll(rec.Body)
	if err != nil {
		t.Fatalf("read response body: %v", err)
	}
	if !strings.Contains(string(body), `"entity_id":44`) || !strings.Contains(string(body), `"remaining_ms":1000`) || !strings.Contains(string(body), `"step"`) || !strings.Contains(string(body), `"next"`) {
		t.Fatalf("unexpected JSON response body %q", string(body))
	}
}

func TestLocalSpawnGroupReturnStepsEndpointRejectsNonLoopbackRemoteAddr(t *testing.T) {
	snapshotter := &stubListSnapshotter{}
	mux := RegisterLocalSpawnGroupReturnStepsEndpoint(NewPprofMux("gamed"), snapshotter.Snapshot)

	req := httptest.NewRequest(http.MethodGet, "/local/spawn-group-return-steps", nil)
	req.RemoteAddr = "198.51.100.10:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected status %d, got %d", http.StatusForbidden, rec.Code)
	}
	if snapshotter.calls != 0 {
		t.Fatalf("expected spawn-group return-step snapshotter not to be called, got %d calls", snapshotter.calls)
	}
}

func TestLocalSpawnGroupReturnStepsEndpointRejectsWrongMethod(t *testing.T) {
	snapshotter := &stubListSnapshotter{}
	mux := RegisterLocalSpawnGroupReturnStepsEndpoint(NewPprofMux("gamed"), snapshotter.Snapshot)

	req := httptest.NewRequest(http.MethodPost, "/local/spawn-group-return-steps", strings.NewReader("ignored"))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected status %d, got %d", http.StatusMethodNotAllowed, rec.Code)
	}
	if snapshotter.calls != 0 {
		t.Fatalf("expected spawn-group return-step snapshotter not to be called, got %d calls", snapshotter.calls)
	}
}

func TestLocalSpawnGroupReturnStepEndpointReturnsExactSnapshotForLoopbackGet(t *testing.T) {
	snapshot := map[string]any{"entity_id": uint64(44), "ready_at": "2026-07-25T12:00:00Z", "remaining_ms": int64(1000), "actor": map[string]any{"entity_id": uint64(44), "spawn_group_ref": "practice.return_step"}, "step": map[string]any{"next": map[string]any{"x": int32(2201)}}}
	mux := RegisterLocalSpawnGroupReturnStepSnapshotEndpoint(NewPprofMux("gamed"), func(entityID uint64) (any, bool) {
		if entityID != 44 {
			return nil, false
		}
		return snapshot, true
	})

	req := httptest.NewRequest(http.MethodGet, "/local/spawn-group-return-steps/44", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, rec.Code)
	}
	if contentType := rec.Header().Get("Content-Type"); !strings.Contains(contentType, "application/json") {
		t.Fatalf("expected application/json content type, got %q", contentType)
	}
	body, err := io.ReadAll(rec.Body)
	if err != nil {
		t.Fatalf("read response body: %v", err)
	}
	if !strings.Contains(string(body), `"entity_id":44`) || !strings.Contains(string(body), `"remaining_ms":1000`) || !strings.Contains(string(body), `"step"`) || !strings.Contains(string(body), `"next"`) {
		t.Fatalf("unexpected JSON response body %q", string(body))
	}
}

func TestLocalSpawnGroupReturnStepEndpointRejectsInvalidEntityID(t *testing.T) {
	mux := RegisterLocalSpawnGroupReturnStepSnapshotEndpoint(NewPprofMux("gamed"), func(uint64) (any, bool) {
		t.Fatal("spawn-group return-step lookup should not be called for invalid entity IDs")
		return nil, false
	})

	req := httptest.NewRequest(http.MethodGet, "/local/spawn-group-return-steps/not-an-id", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected status %d, got %d", http.StatusBadRequest, rec.Code)
	}
}

func TestLocalSpawnGroupReturnStepSnapshotEndpointRejectsNonLoopbackRemoteAddr(t *testing.T) {
	mux := RegisterLocalSpawnGroupReturnStepSnapshotEndpoint(NewPprofMux("gamed"), func(uint64) (any, bool) {
		t.Fatal("spawn-group return-step lookup should not be called for non-loopback callers")
		return nil, false
	})

	req := httptest.NewRequest(http.MethodGet, "/local/spawn-group-return-steps/44", nil)
	req.RemoteAddr = "198.51.100.10:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected status %d, got %d", http.StatusForbidden, rec.Code)
	}
}

func TestLocalSpawnGroupReturnStepSnapshotEndpointRejectsWrongMethod(t *testing.T) {
	mux := RegisterLocalSpawnGroupReturnStepSnapshotEndpoint(NewPprofMux("gamed"), func(uint64) (any, bool) {
		t.Fatal("spawn-group return-step lookup should not be called for wrong methods")
		return nil, false
	})

	req := httptest.NewRequest(http.MethodPost, "/local/spawn-group-return-steps/44", strings.NewReader("ignored"))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected status %d, got %d", http.StatusMethodNotAllowed, rec.Code)
	}
}

func TestLocalSpawnGroupReturnStepSnapshotEndpointReturnsNotFoundForMissingEntityID(t *testing.T) {
	mux := RegisterLocalSpawnGroupReturnStepSnapshotEndpoint(NewPprofMux("gamed"), func(uint64) (any, bool) {
		return nil, false
	})

	req := httptest.NewRequest(http.MethodGet, "/local/spawn-group-return-steps/44", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected status %d, got %d", http.StatusNotFound, rec.Code)
	}
}

func TestLocalSpawnGroupChaseStepsEndpointReturnsJSONSnapshotsForLoopbackGet(t *testing.T) {
	snapshotter := &stubListSnapshotter{snapshots: []map[string]any{{"entity_id": uint64(55), "ready_at": "2026-07-25T12:00:00Z", "remaining_ms": int64(5000), "actor": map[string]any{"entity_id": uint64(55), "spawn_group_ref": "practice.chase_step"}, "step": map[string]any{"next": map[string]any{"x": int32(1800)}}}}}
	mux := RegisterLocalSpawnGroupChaseStepsEndpoint(NewPprofMux("gamed"), snapshotter.Snapshot)

	req := httptest.NewRequest(http.MethodGet, "/local/spawn-group-chase-steps", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, rec.Code)
	}
	if snapshotter.calls != 1 {
		t.Fatalf("expected spawn-group chase-step snapshotter call, got %d calls", snapshotter.calls)
	}
	if contentType := rec.Header().Get("Content-Type"); !strings.Contains(contentType, "application/json") {
		t.Fatalf("expected application/json content type, got %q", contentType)
	}
	body, err := io.ReadAll(rec.Body)
	if err != nil {
		t.Fatalf("read response body: %v", err)
	}
	if !strings.Contains(string(body), `"entity_id":55`) || !strings.Contains(string(body), `"remaining_ms":5000`) || !strings.Contains(string(body), `"step"`) || !strings.Contains(string(body), `"next"`) {
		t.Fatalf("unexpected JSON response body %q", string(body))
	}
}

func TestLocalSpawnGroupChaseStepsEndpointRejectsNonLoopbackRemoteAddr(t *testing.T) {
	snapshotter := &stubListSnapshotter{}
	mux := RegisterLocalSpawnGroupChaseStepsEndpoint(NewPprofMux("gamed"), snapshotter.Snapshot)

	req := httptest.NewRequest(http.MethodGet, "/local/spawn-group-chase-steps", nil)
	req.RemoteAddr = "198.51.100.10:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected status %d, got %d", http.StatusForbidden, rec.Code)
	}
	if snapshotter.calls != 0 {
		t.Fatalf("expected spawn-group chase-step snapshotter not to be called, got %d calls", snapshotter.calls)
	}
}

func TestLocalSpawnGroupChaseStepsEndpointRejectsWrongMethod(t *testing.T) {
	snapshotter := &stubListSnapshotter{}
	mux := RegisterLocalSpawnGroupChaseStepsEndpoint(NewPprofMux("gamed"), snapshotter.Snapshot)

	req := httptest.NewRequest(http.MethodPost, "/local/spawn-group-chase-steps", strings.NewReader("ignored"))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected status %d, got %d", http.StatusMethodNotAllowed, rec.Code)
	}
	if snapshotter.calls != 0 {
		t.Fatalf("expected spawn-group chase-step snapshotter not to be called, got %d calls", snapshotter.calls)
	}
}

func TestLocalSpawnGroupChaseStepEndpointReturnsExactSnapshotForLoopbackGet(t *testing.T) {
	snapshot := map[string]any{"entity_id": uint64(55), "ready_at": "2026-07-25T12:00:00Z", "remaining_ms": int64(5000), "actor": map[string]any{"entity_id": uint64(55), "spawn_group_ref": "practice.chase_step"}, "step": map[string]any{"next": map[string]any{"x": int32(1800)}}}
	mux := RegisterLocalSpawnGroupChaseStepSnapshotEndpoint(NewPprofMux("gamed"), func(entityID uint64) (any, bool) {
		if entityID != 55 {
			return nil, false
		}
		return snapshot, true
	})

	req := httptest.NewRequest(http.MethodGet, "/local/spawn-group-chase-steps/55", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, rec.Code)
	}
	if contentType := rec.Header().Get("Content-Type"); !strings.Contains(contentType, "application/json") {
		t.Fatalf("expected application/json content type, got %q", contentType)
	}
	body, err := io.ReadAll(rec.Body)
	if err != nil {
		t.Fatalf("read response body: %v", err)
	}
	if !strings.Contains(string(body), `"entity_id":55`) || !strings.Contains(string(body), `"remaining_ms":5000`) || !strings.Contains(string(body), `"step"`) || !strings.Contains(string(body), `"next"`) {
		t.Fatalf("unexpected JSON response body %q", string(body))
	}
}

func TestLocalSpawnGroupChaseStepEndpointRejectsInvalidEntityID(t *testing.T) {
	mux := RegisterLocalSpawnGroupChaseStepSnapshotEndpoint(NewPprofMux("gamed"), func(uint64) (any, bool) {
		t.Fatal("spawn-group chase-step lookup should not be called for invalid entity IDs")
		return nil, false
	})

	req := httptest.NewRequest(http.MethodGet, "/local/spawn-group-chase-steps/not-an-id", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected status %d, got %d", http.StatusBadRequest, rec.Code)
	}
}

func TestLocalSpawnGroupChaseStepSnapshotEndpointRejectsNonLoopbackRemoteAddr(t *testing.T) {
	mux := RegisterLocalSpawnGroupChaseStepSnapshotEndpoint(NewPprofMux("gamed"), func(uint64) (any, bool) {
		t.Fatal("spawn-group chase-step lookup should not be called for non-loopback callers")
		return nil, false
	})

	req := httptest.NewRequest(http.MethodGet, "/local/spawn-group-chase-steps/55", nil)
	req.RemoteAddr = "198.51.100.10:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected status %d, got %d", http.StatusForbidden, rec.Code)
	}
}

func TestLocalSpawnGroupChaseStepSnapshotEndpointRejectsWrongMethod(t *testing.T) {
	mux := RegisterLocalSpawnGroupChaseStepSnapshotEndpoint(NewPprofMux("gamed"), func(uint64) (any, bool) {
		t.Fatal("spawn-group chase-step lookup should not be called for wrong methods")
		return nil, false
	})

	req := httptest.NewRequest(http.MethodPost, "/local/spawn-group-chase-steps/55", strings.NewReader("ignored"))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected status %d, got %d", http.StatusMethodNotAllowed, rec.Code)
	}
}

func TestLocalSpawnGroupChaseStepSnapshotEndpointReturnsNotFoundForMissingEntityID(t *testing.T) {
	mux := RegisterLocalSpawnGroupChaseStepSnapshotEndpoint(NewPprofMux("gamed"), func(uint64) (any, bool) {
		return nil, false
	})

	req := httptest.NewRequest(http.MethodGet, "/local/spawn-group-chase-steps/55", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected status %d, got %d", http.StatusNotFound, rec.Code)
	}
}

func TestLocalSpawnGroupHomewardStepsEndpointReturnsJSONSnapshotsForLoopbackGet(t *testing.T) {
	snapshotter := &stubListSnapshotter{snapshots: []map[string]any{{"entity_id": uint64(66), "ready_at": "2026-07-25T12:00:00Z", "remaining_ms": int64(1000), "actor": map[string]any{"entity_id": uint64(66), "spawn_group_ref": "practice.homeward_step"}, "step": map[string]any{"next": map[string]any{"x": int32(1700)}}}}}
	mux := RegisterLocalSpawnGroupHomewardStepsEndpoint(NewPprofMux("gamed"), snapshotter.Snapshot)

	req := httptest.NewRequest(http.MethodGet, "/local/spawn-group-homeward-steps", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, rec.Code)
	}
	if snapshotter.calls != 1 {
		t.Fatalf("expected spawn-group homeward-step snapshotter call, got %d calls", snapshotter.calls)
	}
	if contentType := rec.Header().Get("Content-Type"); !strings.Contains(contentType, "application/json") {
		t.Fatalf("expected application/json content type, got %q", contentType)
	}
	body, err := io.ReadAll(rec.Body)
	if err != nil {
		t.Fatalf("read response body: %v", err)
	}
	if !strings.Contains(string(body), `"entity_id":66`) || !strings.Contains(string(body), `"remaining_ms":1000`) || !strings.Contains(string(body), `"step"`) || !strings.Contains(string(body), `"next"`) {
		t.Fatalf("unexpected JSON response body %q", string(body))
	}
}

func TestLocalSpawnGroupHomewardStepsEndpointRejectsNonLoopbackRemoteAddr(t *testing.T) {
	snapshotter := &stubListSnapshotter{}
	mux := RegisterLocalSpawnGroupHomewardStepsEndpoint(NewPprofMux("gamed"), snapshotter.Snapshot)

	req := httptest.NewRequest(http.MethodGet, "/local/spawn-group-homeward-steps", nil)
	req.RemoteAddr = "198.51.100.10:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected status %d, got %d", http.StatusForbidden, rec.Code)
	}
	if snapshotter.calls != 0 {
		t.Fatalf("expected spawn-group homeward-step snapshotter not to be called, got %d calls", snapshotter.calls)
	}
}

func TestLocalSpawnGroupHomewardStepsEndpointRejectsWrongMethod(t *testing.T) {
	snapshotter := &stubListSnapshotter{}
	mux := RegisterLocalSpawnGroupHomewardStepsEndpoint(NewPprofMux("gamed"), snapshotter.Snapshot)

	req := httptest.NewRequest(http.MethodPost, "/local/spawn-group-homeward-steps", strings.NewReader("ignored"))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected status %d, got %d", http.StatusMethodNotAllowed, rec.Code)
	}
	if snapshotter.calls != 0 {
		t.Fatalf("expected spawn-group homeward-step snapshotter not to be called, got %d calls", snapshotter.calls)
	}
}

func TestLocalSpawnGroupHomewardStepEndpointReturnsExactSnapshotForLoopbackGet(t *testing.T) {
	snapshot := map[string]any{"entity_id": uint64(66), "ready_at": "2026-07-25T12:00:00Z", "remaining_ms": int64(1000), "actor": map[string]any{"entity_id": uint64(66), "spawn_group_ref": "practice.homeward_step"}, "step": map[string]any{"next": map[string]any{"x": int32(1700)}}}
	mux := RegisterLocalSpawnGroupHomewardStepSnapshotEndpoint(NewPprofMux("gamed"), func(entityID uint64) (any, bool) {
		if entityID != 66 {
			return nil, false
		}
		return snapshot, true
	})

	req := httptest.NewRequest(http.MethodGet, "/local/spawn-group-homeward-steps/66", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, rec.Code)
	}
	if contentType := rec.Header().Get("Content-Type"); !strings.Contains(contentType, "application/json") {
		t.Fatalf("expected application/json content type, got %q", contentType)
	}
	body, err := io.ReadAll(rec.Body)
	if err != nil {
		t.Fatalf("read response body: %v", err)
	}
	if !strings.Contains(string(body), `"entity_id":66`) || !strings.Contains(string(body), `"remaining_ms":1000`) || !strings.Contains(string(body), `"step"`) || !strings.Contains(string(body), `"next"`) {
		t.Fatalf("unexpected JSON response body %q", string(body))
	}
}

func TestLocalSpawnGroupHomewardStepEndpointRejectsInvalidEntityID(t *testing.T) {
	mux := RegisterLocalSpawnGroupHomewardStepSnapshotEndpoint(NewPprofMux("gamed"), func(uint64) (any, bool) {
		t.Fatal("spawn-group homeward-step lookup should not be called for invalid entity IDs")
		return nil, false
	})

	req := httptest.NewRequest(http.MethodGet, "/local/spawn-group-homeward-steps/not-an-id", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected status %d, got %d", http.StatusBadRequest, rec.Code)
	}
}

func TestLocalSpawnGroupHomewardStepSnapshotEndpointRejectsNonLoopbackRemoteAddr(t *testing.T) {
	mux := RegisterLocalSpawnGroupHomewardStepSnapshotEndpoint(NewPprofMux("gamed"), func(uint64) (any, bool) {
		t.Fatal("spawn-group homeward-step lookup should not be called for non-loopback callers")
		return nil, false
	})

	req := httptest.NewRequest(http.MethodGet, "/local/spawn-group-homeward-steps/66", nil)
	req.RemoteAddr = "198.51.100.10:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected status %d, got %d", http.StatusForbidden, rec.Code)
	}
}

func TestLocalSpawnGroupHomewardStepSnapshotEndpointRejectsWrongMethod(t *testing.T) {
	mux := RegisterLocalSpawnGroupHomewardStepSnapshotEndpoint(NewPprofMux("gamed"), func(uint64) (any, bool) {
		t.Fatal("spawn-group homeward-step lookup should not be called for wrong methods")
		return nil, false
	})

	req := httptest.NewRequest(http.MethodPost, "/local/spawn-group-homeward-steps/66", strings.NewReader("ignored"))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected status %d, got %d", http.StatusMethodNotAllowed, rec.Code)
	}
}

func TestLocalSpawnGroupHomewardStepSnapshotEndpointReturnsNotFoundForMissingEntityID(t *testing.T) {
	mux := RegisterLocalSpawnGroupHomewardStepSnapshotEndpoint(NewPprofMux("gamed"), func(uint64) (any, bool) {
		return nil, false
	})

	req := httptest.NewRequest(http.MethodGet, "/local/spawn-group-homeward-steps/66", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected status %d, got %d", http.StatusNotFound, rec.Code)
	}
}

func TestLocalSpawnGroupReturnHomeEndpointReturnsJSONSnapshotForLoopbackPost(t *testing.T) {
	snapshot := map[string]any{
		"actor":           map[string]any{"entity_id": uint64(44), "name": "Practice Wolf", "spawn_group_ref": "practice.wolf_1", "x": int32(1700), "y": int32(2800)},
		"home":            map[string]any{"map_index": uint32(42), "x": int32(1700), "y": int32(2800)},
		"current":         map[string]any{"map_index": uint32(42), "x": int32(1700), "y": int32(2800)},
		"radius":          int32(400),
		"status":          "at_home",
		"return_required": false,
	}
	mux := RegisterLocalSpawnGroupReturnHomeEndpoint(NewPprofMux("gamed"), func(entityID uint64) (any, bool) {
		if entityID != 44 {
			return nil, false
		}
		return snapshot, true
	})

	req := httptest.NewRequest(http.MethodPost, "/local/spawn-groups/44/return-home", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d body %q", http.StatusOK, rec.Code, rec.Body.String())
	}
	if contentType := rec.Header().Get("Content-Type"); !strings.Contains(contentType, "application/json") {
		t.Fatalf("expected application/json content type, got %q", contentType)
	}
	body := rec.Body.String()
	for _, want := range []string{`"entity_id":44`, `"spawn_group_ref":"practice.wolf_1"`, `"status":"at_home"`, `"return_required":false`} {
		if !strings.Contains(body, want) {
			t.Fatalf("expected response body to contain %s, got %q", want, body)
		}
	}
}

func TestLocalSpawnGroupReturnHomeEndpointRejectsInvalidRequestBeforeCallback(t *testing.T) {
	mux := RegisterLocalSpawnGroupReturnHomeEndpoint(NewPprofMux("gamed"), func(uint64) (any, bool) {
		t.Fatal("spawn-group return-home callback should not be called for invalid requests")
		return nil, false
	})

	for _, path := range []string{"/local/spawn-groups/not-an-id/return-home", "/local/spawn-groups/0/return-home", "/local/spawn-groups/44/return-home/extra"} {
		req := httptest.NewRequest(http.MethodPost, path, nil)
		req.RemoteAddr = "127.0.0.1:12345"
		rec := httptest.NewRecorder()

		mux.ServeHTTP(rec, req)

		if rec.Code != http.StatusBadRequest {
			t.Fatalf("expected status %d for %s, got %d", http.StatusBadRequest, path, rec.Code)
		}
	}
}

func TestLocalSpawnGroupReturnHomeEndpointRejectsNonLoopbackRemoteAddr(t *testing.T) {
	mux := RegisterLocalSpawnGroupReturnHomeEndpoint(NewPprofMux("gamed"), func(uint64) (any, bool) {
		t.Fatal("spawn-group return-home callback should not be called for non-loopback callers")
		return nil, false
	})

	req := httptest.NewRequest(http.MethodPost, "/local/spawn-groups/44/return-home", nil)
	req.RemoteAddr = "198.51.100.10:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected status %d, got %d", http.StatusForbidden, rec.Code)
	}
}

func TestLocalSpawnGroupReturnHomeEndpointRejectsWrongMethod(t *testing.T) {
	mux := RegisterLocalSpawnGroupReturnHomeEndpoint(NewPprofMux("gamed"), func(uint64) (any, bool) {
		t.Fatal("spawn-group return-home callback should not be called for wrong methods")
		return nil, false
	})

	req := httptest.NewRequest(http.MethodGet, "/local/spawn-groups/44/return-home", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected status %d, got %d", http.StatusMethodNotAllowed, rec.Code)
	}
}

func TestLocalSpawnGroupReturnHomeEndpointReturnsNotFoundForMissingEntityID(t *testing.T) {
	mux := RegisterLocalSpawnGroupReturnHomeEndpoint(NewPprofMux("gamed"), func(uint64) (any, bool) {
		return nil, false
	})

	req := httptest.NewRequest(http.MethodPost, "/local/spawn-groups/44/return-home", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected status %d, got %d", http.StatusNotFound, rec.Code)
	}
}

func TestLocalSpawnGroupReturnStepEndpointReturnsJSONSnapshotForLoopbackPost(t *testing.T) {
	snapshot := map[string]any{
		"actor": map[string]any{"entity_id": uint64(44), "name": "Practice Wolf", "spawn_group_ref": "practice.wolf_1", "x": int32(2201), "y": int32(2800)},
		"step": map[string]any{
			"home":            map[string]any{"map_index": uint32(42), "x": int32(1700), "y": int32(2800)},
			"current":         map[string]any{"map_index": uint32(42), "x": int32(2301), "y": int32(2800)},
			"next":            map[string]any{"map_index": uint32(42), "x": int32(2201), "y": int32(2800)},
			"radius":          int32(400),
			"status":          "return_required",
			"return_required": true,
			"return_target":   map[string]any{"map_index": uint32(42), "x": int32(1700), "y": int32(2800)},
			"complete":        false,
		},
	}
	mux := RegisterLocalSpawnGroupReturnStepEndpoint(NewPprofMux("gamed"), func(entityID uint64, maxStep int32) (any, bool) {
		if entityID != 44 || maxStep != 100 {
			return nil, false
		}
		return snapshot, true
	})

	req := httptest.NewRequest(http.MethodPost, "/local/spawn-groups/44/return-step?max_step=100", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d body %q", http.StatusOK, rec.Code, rec.Body.String())
	}
	if contentType := rec.Header().Get("Content-Type"); !strings.Contains(contentType, "application/json") {
		t.Fatalf("expected application/json content type, got %q", contentType)
	}
	body := rec.Body.String()
	for _, want := range []string{`"entity_id":44`, `"spawn_group_ref":"practice.wolf_1"`, `"next":{"map_index":42,"x":2201,"y":2800}`, `"status":"return_required"`, `"complete":false`} {
		if !strings.Contains(body, want) {
			t.Fatalf("expected response body to contain %s, got %q", want, body)
		}
	}
}

func TestLocalSpawnGroupReturnStepEndpointRejectsInvalidRequestBeforeCallback(t *testing.T) {
	mux := RegisterLocalSpawnGroupReturnStepEndpoint(NewPprofMux("gamed"), func(uint64, int32) (any, bool) {
		t.Fatal("spawn-group return-step callback should not be called for invalid requests")
		return nil, false
	})

	for _, path := range []string{"/local/spawn-groups/not-an-id/return-step?max_step=100", "/local/spawn-groups/0/return-step?max_step=100", "/local/spawn-groups/44/return-step?max_step=0", "/local/spawn-groups/44/return-step?max_step=-1", "/local/spawn-groups/44/return-step?max_step=abc"} {
		req := httptest.NewRequest(http.MethodPost, path, nil)
		req.RemoteAddr = "127.0.0.1:12345"
		rec := httptest.NewRecorder()

		mux.ServeHTTP(rec, req)

		if rec.Code != http.StatusBadRequest {
			t.Fatalf("expected status %d for %s, got %d", http.StatusBadRequest, path, rec.Code)
		}
	}
}

func TestLocalSpawnGroupReturnStepEndpointRejectsNonLoopbackRemoteAddr(t *testing.T) {
	mux := RegisterLocalSpawnGroupReturnStepEndpoint(NewPprofMux("gamed"), func(uint64, int32) (any, bool) {
		t.Fatal("spawn-group return-step callback should not be called for non-loopback callers")
		return nil, false
	})

	req := httptest.NewRequest(http.MethodPost, "/local/spawn-groups/44/return-step?max_step=100", nil)
	req.RemoteAddr = "198.51.100.10:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected status %d, got %d", http.StatusForbidden, rec.Code)
	}
}

func TestLocalSpawnGroupReturnStepEndpointRejectsWrongMethod(t *testing.T) {
	mux := RegisterLocalSpawnGroupReturnStepEndpoint(NewPprofMux("gamed"), func(uint64, int32) (any, bool) {
		t.Fatal("spawn-group return-step callback should not be called for wrong methods")
		return nil, false
	})

	req := httptest.NewRequest(http.MethodGet, "/local/spawn-groups/44/return-step?max_step=100", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected status %d, got %d", http.StatusMethodNotAllowed, rec.Code)
	}
}

func TestLocalSpawnGroupReturnStepEndpointReturnsNotFoundForMissingEntityID(t *testing.T) {
	mux := RegisterLocalSpawnGroupReturnStepEndpoint(NewPprofMux("gamed"), func(uint64, int32) (any, bool) {
		return nil, false
	})

	req := httptest.NewRequest(http.MethodPost, "/local/spawn-groups/44/return-step?max_step=100", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected status %d, got %d", http.StatusNotFound, rec.Code)
	}
}

func TestLocalSpawnGroupHomewardStepEndpointReturnsJSONSnapshotForLoopbackPost(t *testing.T) {
	snapshot := map[string]any{
		"actor": map[string]any{"entity_id": uint64(66), "name": "Practice Wolf", "spawn_group_ref": "practice.wolf_homeward", "x": int32(1800), "y": int32(2800)},
		"step": map[string]any{
			"home":            map[string]any{"map_index": uint32(42), "x": int32(1700), "y": int32(2800)},
			"current":         map[string]any{"map_index": uint32(42), "x": int32(1900), "y": int32(2800)},
			"next":            map[string]any{"map_index": uint32(42), "x": int32(1800), "y": int32(2800)},
			"radius":          int32(400),
			"status":          "within_radius",
			"return_required": false,
			"complete":        false,
		},
	}
	mux := RegisterLocalSpawnGroupHomewardStepEndpoint(NewPprofMux("gamed"), func(entityID uint64, maxStep int32) (any, bool) {
		if entityID != 66 || maxStep != 100 {
			return nil, false
		}
		return snapshot, true
	})

	req := httptest.NewRequest(http.MethodPost, "/local/spawn-groups/66/homeward-step?max_step=100", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d body %q", http.StatusOK, rec.Code, rec.Body.String())
	}
	if contentType := rec.Header().Get("Content-Type"); !strings.Contains(contentType, "application/json") {
		t.Fatalf("expected application/json content type, got %q", contentType)
	}
	body := rec.Body.String()
	for _, want := range []string{`"entity_id":66`, `"spawn_group_ref":"practice.wolf_homeward"`, `"next":{"map_index":42,"x":1800,"y":2800}`, `"status":"within_radius"`, `"complete":false`} {
		if !strings.Contains(body, want) {
			t.Fatalf("expected response body to contain %s, got %q", want, body)
		}
	}
}

func TestLocalSpawnGroupHomewardStepEndpointRejectsInvalidRequestBeforeCallback(t *testing.T) {
	mux := RegisterLocalSpawnGroupHomewardStepEndpoint(NewPprofMux("gamed"), func(uint64, int32) (any, bool) {
		t.Fatal("spawn-group homeward-step callback should not be called for invalid requests")
		return nil, false
	})

	for _, path := range []string{"/local/spawn-groups/not-an-id/homeward-step?max_step=100", "/local/spawn-groups/0/homeward-step?max_step=100", "/local/spawn-groups/66/homeward-step?max_step=0", "/local/spawn-groups/66/homeward-step?max_step=-1", "/local/spawn-groups/66/homeward-step?max_step=abc"} {
		req := httptest.NewRequest(http.MethodPost, path, nil)
		req.RemoteAddr = "127.0.0.1:12345"
		rec := httptest.NewRecorder()

		mux.ServeHTTP(rec, req)

		if rec.Code != http.StatusBadRequest {
			t.Fatalf("expected status %d for %s, got %d", http.StatusBadRequest, path, rec.Code)
		}
	}
}

func TestLocalSpawnGroupHomewardStepEndpointRejectsNonLoopbackRemoteAddr(t *testing.T) {
	mux := RegisterLocalSpawnGroupHomewardStepEndpoint(NewPprofMux("gamed"), func(uint64, int32) (any, bool) {
		t.Fatal("spawn-group homeward-step callback should not be called for non-loopback callers")
		return nil, false
	})

	req := httptest.NewRequest(http.MethodPost, "/local/spawn-groups/66/homeward-step?max_step=100", nil)
	req.RemoteAddr = "198.51.100.10:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected status %d, got %d", http.StatusForbidden, rec.Code)
	}
}

func TestLocalSpawnGroupHomewardStepEndpointRejectsWrongMethod(t *testing.T) {
	mux := RegisterLocalSpawnGroupHomewardStepEndpoint(NewPprofMux("gamed"), func(uint64, int32) (any, bool) {
		t.Fatal("spawn-group homeward-step callback should not be called for wrong methods")
		return nil, false
	})

	req := httptest.NewRequest(http.MethodGet, "/local/spawn-groups/66/homeward-step?max_step=100", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected status %d, got %d", http.StatusMethodNotAllowed, rec.Code)
	}
}

func TestLocalSpawnGroupHomewardStepEndpointReturnsNotFoundForMissingEntityID(t *testing.T) {
	mux := RegisterLocalSpawnGroupHomewardStepEndpoint(NewPprofMux("gamed"), func(uint64, int32) (any, bool) {
		return nil, false
	})

	req := httptest.NewRequest(http.MethodPost, "/local/spawn-groups/66/homeward-step?max_step=100", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected status %d, got %d", http.StatusNotFound, rec.Code)
	}
}

func TestLocalStaticActorCombatProfileEndpointRegistersProfileForLoopbackPost(t *testing.T) {
	const profile = "ops_profile_wolf"
	worldruntime.UnregisterStaticActorCombatProfileForTest(profile)
	t.Cleanup(func() { worldruntime.UnregisterStaticActorCombatProfileForTest(profile) })

	mux := RegisterLocalStaticActorCombatProfileEndpoint(NewPprofMux("gamed"))
	body := `{"profile":"ops_profile_wolf","max_hp":24,"attack_value":9,"defense_value":4,"level":7,"rank":2,"respawn_delay_ms":1500,"retaliation_point_delta":-2,"death_reward":{"experience":30,"gold":11,"drop_vnums":[27002,27001]}}`
	req := httptest.NewRequest(http.MethodPost, "/local/static-actor-combat-profiles", strings.NewReader(body))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d body %q", http.StatusOK, rec.Code, rec.Body.String())
	}
	if contentType := rec.Header().Get("Content-Type"); !strings.Contains(contentType, "application/json") {
		t.Fatalf("expected application/json content type, got %q", contentType)
	}
	defaults, ok := worldruntime.BootstrapStaticActorCombatProfileDefaults(profile)
	if !ok {
		t.Fatalf("expected profile %q to be registered", profile)
	}
	if defaults.MaxHP != 24 || defaults.DamagePerNormalAttack != 5 || defaults.AttackValue != 9 || defaults.DefenseValue != 4 || defaults.Level != 7 || defaults.Rank != 2 || defaults.RespawnDelay.String() != "1.5s" || defaults.RetaliationPointDelta != -2 {
		t.Fatalf("unexpected registered defaults: %+v", defaults)
	}
	if defaults.DeathReward.Experience != 30 || defaults.DeathReward.Gold != 11 || len(defaults.DeathReward.DropVnums) != 2 || defaults.DeathReward.DropVnums[0] != 27001 || defaults.DeathReward.DropVnums[1] != 27002 {
		t.Fatalf("unexpected registered death reward: %+v", defaults.DeathReward)
	}
	bodyText := rec.Body.String()
	if !strings.Contains(bodyText, `"profile":"ops_profile_wolf"`) || !strings.Contains(bodyText, `"damage_per_normal_attack":5`) || !strings.Contains(bodyText, `"respawn_delay_ms":1500`) || !strings.Contains(bodyText, `"retaliation_point_delta":-2`) {
		t.Fatalf("unexpected JSON response body %q", bodyText)
	}
}

func TestLocalStaticActorCombatProfileEndpointReturnsProfilesForLoopbackGet(t *testing.T) {
	const profile = "ops_list_wolf"
	worldruntime.UnregisterStaticActorCombatProfileForTest(profile)
	t.Cleanup(func() { worldruntime.UnregisterStaticActorCombatProfileForTest(profile) })
	if !worldruntime.RegisterStaticActorCombatProfile(profile, worldruntime.StaticActorCombatProfileDefaults{
		MaxHP:        24,
		AttackValue:  9,
		DefenseValue: 4,
		Level:        7,
		Rank:         2,
		RespawnDelay: worldruntime.PracticeMobBootstrapRespawnDelay,
		DeathReward:  worldruntime.StaticActorDeathReward{Experience: 30, Gold: 11, DropVnums: []uint32{27002, 27001}},
	}) {
		t.Fatalf("expected %q profile registration to succeed before list endpoint check", profile)
	}

	mux := RegisterLocalStaticActorCombatProfileEndpoint(NewPprofMux("gamed"))
	req := httptest.NewRequest(http.MethodGet, "/local/static-actor-combat-profiles", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d body %q", http.StatusOK, rec.Code, rec.Body.String())
	}
	if contentType := rec.Header().Get("Content-Type"); !strings.Contains(contentType, "application/json") {
		t.Fatalf("expected application/json content type, got %q", contentType)
	}
	bodyText := rec.Body.String()
	if !strings.Contains(bodyText, `"profile":"practice_mob"`) || !strings.Contains(bodyText, `"profile":"training_dummy"`) || !strings.Contains(bodyText, `"profile":"ops_list_wolf"`) {
		t.Fatalf("expected built-in and registered profiles in JSON response body %q", bodyText)
	}
	if !strings.Contains(bodyText, `"damage_per_normal_attack":5`) || !strings.Contains(bodyText, `"respawn_delay_ms":2000`) || !strings.Contains(bodyText, `"drop_vnums":[27001,27002]`) {
		t.Fatalf("expected canonical profile defaults and normalized reward drops in JSON response body %q", bodyText)
	}
}

func TestLocalStaticActorCombatProfileEndpointWrapsProfilesInObjectForLoopbackGet(t *testing.T) {
	const profile = "ops_wrapped_profile_wolf"
	worldruntime.UnregisterStaticActorCombatProfileForTest(profile)
	t.Cleanup(func() { worldruntime.UnregisterStaticActorCombatProfileForTest(profile) })
	if !worldruntime.RegisterStaticActorCombatProfile(profile, worldruntime.StaticActorCombatProfileDefaults{MaxHP: 18, AttackValue: 6, DefenseValue: 2, RespawnDelay: 1200 * time.Millisecond}) {
		t.Fatalf("expected %q profile registration to succeed", profile)
	}

	mux := RegisterLocalStaticActorCombatProfileEndpoint(NewPprofMux("gamed"))
	req := httptest.NewRequest(http.MethodGet, "/local/static-actor-combat-profiles", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d body %q", http.StatusOK, rec.Code, rec.Body.String())
	}
	trimmed := bytes.TrimSpace(rec.Body.Bytes())
	if len(trimmed) == 0 || trimmed[0] != '{' {
		t.Fatalf("expected wrapped combat-profile JSON object, got %q", string(trimmed))
	}
	var got struct {
		Profiles []worldruntime.StaticActorCombatProfileSnapshot `json:"profiles"`
	}
	if err := json.Unmarshal(trimmed, &got); err != nil {
		t.Fatalf("decode wrapped combat-profile list: %v", err)
	}
	seen := map[string]bool{}
	for _, snapshot := range got.Profiles {
		seen[snapshot.Profile] = true
	}
	for _, want := range []string{worldruntime.StaticActorCombatProfileTrainingDummy, worldruntime.StaticActorCombatProfilePracticeMob, profile} {
		if !seen[want] {
			t.Fatalf("expected wrapped profile list to include %q, got %+v", want, got.Profiles)
		}
	}
}

func TestLocalStaticActorCombatProfileEndpointRejectsInvalidProfile(t *testing.T) {
	mux := RegisterLocalStaticActorCombatProfileEndpoint(NewPprofMux("gamed"))
	req := httptest.NewRequest(http.MethodPost, "/local/static-actor-combat-profiles", strings.NewReader(`{"profile":"practice_mob","max_hp":24,"attack_value":9,"respawn_delay_ms":1500}`))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected status %d, got %d", http.StatusBadRequest, rec.Code)
	}
}

func TestLocalStaticActorCombatProfileEndpointRejectsPaddedProfileName(t *testing.T) {
	const profile = "ops_padded_profile"
	worldruntime.UnregisterStaticActorCombatProfileForTest(profile)
	t.Cleanup(func() { worldruntime.UnregisterStaticActorCombatProfileForTest(profile) })

	mux := RegisterLocalStaticActorCombatProfileEndpoint(NewPprofMux("gamed"))
	req := httptest.NewRequest(http.MethodPost, "/local/static-actor-combat-profiles", strings.NewReader(`{"profile":" ops_padded_profile ","max_hp":24,"attack_value":9,"defense_value":4,"respawn_delay_ms":1500}`))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected status %d for padded profile, got %d body %q", http.StatusBadRequest, rec.Code, rec.Body.String())
	}
	if _, ok := worldruntime.BootstrapStaticActorCombatProfileDefaults(profile); ok {
		t.Fatalf("expected padded profile request not to register %q", profile)
	}
}

func TestLocalStaticActorCombatProfileEndpointRejectsNonLoopbackRemoteAddr(t *testing.T) {
	mux := RegisterLocalStaticActorCombatProfileEndpoint(NewPprofMux("gamed"))
	req := httptest.NewRequest(http.MethodPost, "/local/static-actor-combat-profiles", strings.NewReader(`{"profile":"ops_remote_wolf","max_hp":24,"attack_value":9,"respawn_delay_ms":1500}`))
	req.RemoteAddr = "198.51.100.10:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected status %d, got %d", http.StatusForbidden, rec.Code)
	}
}

func TestLocalStaticActorCombatProfileEndpointRejectsWrongMethod(t *testing.T) {
	mux := RegisterLocalStaticActorCombatProfileEndpoint(NewPprofMux("gamed"))
	req := httptest.NewRequest(http.MethodPut, "/local/static-actor-combat-profiles", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected status %d, got %d", http.StatusMethodNotAllowed, rec.Code)
	}
}

func TestLocalStaticActorCombatProfileEndpointListsProfilesForLoopbackGet(t *testing.T) {
	const profile = "ops_profile_snapshot_wolf"
	worldruntime.UnregisterStaticActorCombatProfileForTest(profile)
	t.Cleanup(func() { worldruntime.UnregisterStaticActorCombatProfileForTest(profile) })
	if !worldruntime.RegisterStaticActorCombatProfile(profile, worldruntime.StaticActorCombatProfileDefaults{MaxHP: 18, AttackValue: 6, DefenseValue: 2, RespawnDelay: 1200 * time.Millisecond}) {
		t.Fatalf("expected %q profile registration to succeed", profile)
	}
	mux := RegisterLocalStaticActorCombatProfileEndpoint(NewPprofMux("gamed"))
	req := httptest.NewRequest(http.MethodGet, "/local/static-actor-combat-profiles", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d body %q", http.StatusOK, rec.Code, rec.Body.String())
	}
	if contentType := rec.Header().Get("Content-Type"); !strings.Contains(contentType, "application/json") {
		t.Fatalf("expected application/json content type, got %q", contentType)
	}
	body := rec.Body.String()
	if !strings.Contains(body, `"profile":"training_dummy"`) || !strings.Contains(body, `"profile":"practice_mob"`) || !strings.Contains(body, `"profile":"ops_profile_snapshot_wolf"`) {
		t.Fatalf("expected built-in and registered profiles in response body, got %q", body)
	}
	if !strings.Contains(body, `"damage_per_normal_attack":4`) || !strings.Contains(body, `"respawn_delay_ms":1200`) {
		t.Fatalf("expected canonical registered profile defaults in response body, got %q", body)
	}
}

func TestLocalStaticActorCombatProfileEndpointRejectsNonLoopbackList(t *testing.T) {
	mux := RegisterLocalStaticActorCombatProfileEndpoint(NewPprofMux("gamed"))
	req := httptest.NewRequest(http.MethodGet, "/local/static-actor-combat-profiles", nil)
	req.RemoteAddr = "198.51.100.10:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected status %d, got %d", http.StatusForbidden, rec.Code)
	}
}

func TestLocalCombatTargetsEndpointReturnsJSONSnapshotsForLoopbackGet(t *testing.T) {
	snapshotter := &stubListSnapshotter{snapshots: []map[string]any{{"subject_entity_id": uint64(17), "subject": map[string]any{"name": "MkmkSura", "vid": uint32(99), "map_index": uint32(1)}, "target_vid": uint32(22), "snapshot_version": uint64(3), "hp_percent": uint8(80), "target_current_hp": uint8(8), "target_max_hp": uint8(10), "normal_attack_damage": uint8(1), "target_attack_value": uint16(7), "target_defense_value": uint16(2), "engaged_by_entity_id": uint64(17), "engaged_by": map[string]any{"name": "MkmkSura", "vid": uint32(99), "map_index": uint32(1)}, "retaliation_point_delta": int32(-1), "retaliation_server_origin": true, "retaliation_pending": true, "retaliation_ready_at": "2026-08-15T12:00:01Z", "retaliation_remaining_ms": int64(750)}}}
	mux := RegisterLocalCombatTargetsEndpoint(NewPprofMux("gamed"), snapshotter.Snapshot)

	req := httptest.NewRequest(http.MethodGet, "/local/combat-targets", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, rec.Code)
	}
	if snapshotter.calls != 1 {
		t.Fatalf("expected combat-targets snapshotter call, got %d calls", snapshotter.calls)
	}
	if contentType := rec.Header().Get("Content-Type"); !strings.Contains(contentType, "application/json") {
		t.Fatalf("expected application/json content type, got %q", contentType)
	}
	body, err := io.ReadAll(rec.Body)
	if err != nil {
		t.Fatalf("read response body: %v", err)
	}
	if !strings.Contains(string(body), `"target_vid":22`) || !strings.Contains(string(body), `"hp_percent":80`) || !strings.Contains(string(body), `"target_current_hp":8`) || !strings.Contains(string(body), `"target_max_hp":10`) || !strings.Contains(string(body), `"normal_attack_damage":1`) || !strings.Contains(string(body), `"target_attack_value":7`) || !strings.Contains(string(body), `"target_defense_value":2`) || !strings.Contains(string(body), `"subject"`) || !strings.Contains(string(body), `"name":"MkmkSura"`) || !strings.Contains(string(body), `"engaged_by_entity_id":17`) || !strings.Contains(string(body), `"retaliation_point_delta":-1`) || !strings.Contains(string(body), `"retaliation_server_origin":true`) || !strings.Contains(string(body), `"retaliation_pending":true`) || !strings.Contains(string(body), `"retaliation_ready_at":"2026-08-15T12:00:01Z"`) || !strings.Contains(string(body), `"retaliation_remaining_ms":750`) {
		t.Fatalf("unexpected JSON response body %q", string(body))
	}
}

func TestLocalCombatTargetsEndpointRejectsNonLoopbackRemoteAddr(t *testing.T) {
	snapshotter := &stubListSnapshotter{}
	mux := RegisterLocalCombatTargetsEndpoint(NewPprofMux("gamed"), snapshotter.Snapshot)

	req := httptest.NewRequest(http.MethodGet, "/local/combat-targets", nil)
	req.RemoteAddr = "198.51.100.10:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected status %d, got %d", http.StatusForbidden, rec.Code)
	}
	if snapshotter.calls != 0 {
		t.Fatalf("expected combat-targets snapshotter not to be called, got %d calls", snapshotter.calls)
	}
}

func TestLocalCombatTargetsEndpointRejectsWrongMethod(t *testing.T) {
	snapshotter := &stubListSnapshotter{}
	mux := RegisterLocalCombatTargetsEndpoint(NewPprofMux("gamed"), snapshotter.Snapshot)

	req := httptest.NewRequest(http.MethodPost, "/local/combat-targets", strings.NewReader("ignored"))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected status %d, got %d", http.StatusMethodNotAllowed, rec.Code)
	}
	if snapshotter.calls != 0 {
		t.Fatalf("expected combat-targets snapshotter not to be called, got %d calls", snapshotter.calls)
	}
}

func TestLocalCombatTargetEndpointReturnsJSONSnapshotForLoopbackGet(t *testing.T) {
	snapshotter := &stubNamedSnapshotter{snapshots: map[string]any{"MkmkSura": map[string]any{"subject_entity_id": uint64(17), "subject": map[string]any{"name": "MkmkSura", "vid": uint32(99), "map_index": uint32(1)}, "target_vid": uint32(22), "snapshot_version": uint64(3), "hp_percent": uint8(80), "target_current_hp": uint8(8), "target_max_hp": uint8(10), "normal_attack_damage": uint8(1), "target_attack_value": uint16(7), "target_defense_value": uint16(2), "engaged_by_entity_id": uint64(17), "engaged_by": map[string]any{"name": "MkmkSura", "vid": uint32(99), "map_index": uint32(1)}, "retaliation_point_delta": int32(-1), "retaliation_server_origin": true, "retaliation_pending": true, "retaliation_ready_at": "2026-08-15T12:00:01Z", "retaliation_remaining_ms": int64(750)}}}
	mux := RegisterLocalCombatTargetEndpoint(NewPprofMux("gamed"), snapshotter.Snapshot)

	req := httptest.NewRequest(http.MethodGet, "/local/combat-target/MkmkSura", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, rec.Code)
	}
	if snapshotter.calls != 1 || snapshotter.lastName != "MkmkSura" {
		t.Fatalf("expected combat-target snapshotter call for MkmkSura, got calls=%d name=%q", snapshotter.calls, snapshotter.lastName)
	}
	if contentType := rec.Header().Get("Content-Type"); !strings.Contains(contentType, "application/json") {
		t.Fatalf("expected application/json content type, got %q", contentType)
	}
	body, err := io.ReadAll(rec.Body)
	if err != nil {
		t.Fatalf("read response body: %v", err)
	}
	if !strings.Contains(string(body), `"target_vid":22`) || !strings.Contains(string(body), `"hp_percent":80`) || !strings.Contains(string(body), `"target_current_hp":8`) || !strings.Contains(string(body), `"target_max_hp":10`) || !strings.Contains(string(body), `"normal_attack_damage":1`) || !strings.Contains(string(body), `"target_attack_value":7`) || !strings.Contains(string(body), `"target_defense_value":2`) || !strings.Contains(string(body), `"subject"`) || !strings.Contains(string(body), `"name":"MkmkSura"`) || !strings.Contains(string(body), `"engaged_by_entity_id":17`) || !strings.Contains(string(body), `"retaliation_point_delta":-1`) || !strings.Contains(string(body), `"retaliation_server_origin":true`) || !strings.Contains(string(body), `"retaliation_pending":true`) || !strings.Contains(string(body), `"retaliation_ready_at":"2026-08-15T12:00:01Z"`) || !strings.Contains(string(body), `"retaliation_remaining_ms":750`) {
		t.Fatalf("unexpected JSON response body %q", string(body))
	}
}

func TestLocalCombatTargetEndpointRejectsNonLoopbackRemoteAddr(t *testing.T) {
	snapshotter := &stubNamedSnapshotter{}
	mux := RegisterLocalCombatTargetEndpoint(NewPprofMux("gamed"), snapshotter.Snapshot)

	req := httptest.NewRequest(http.MethodGet, "/local/combat-target/MkmkSura", nil)
	req.RemoteAddr = "198.51.100.10:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected status %d, got %d", http.StatusForbidden, rec.Code)
	}
	if snapshotter.calls != 0 {
		t.Fatalf("expected combat-target snapshotter not to be called, got %d calls", snapshotter.calls)
	}
}

func TestLocalCombatTargetEndpointRejectsWrongMethod(t *testing.T) {
	snapshotter := &stubNamedSnapshotter{}
	mux := RegisterLocalCombatTargetEndpoint(NewPprofMux("gamed"), snapshotter.Snapshot)

	req := httptest.NewRequest(http.MethodPost, "/local/combat-target/MkmkSura", strings.NewReader("ignored"))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected status %d, got %d", http.StatusMethodNotAllowed, rec.Code)
	}
	if snapshotter.calls != 0 {
		t.Fatalf("expected combat-target snapshotter not to be called, got %d calls", snapshotter.calls)
	}
}

func TestLocalCombatTargetEndpointReturnsNotFoundForMissingSnapshot(t *testing.T) {
	snapshotter := &stubNamedSnapshotter{}
	mux := RegisterLocalCombatTargetEndpoint(NewPprofMux("gamed"), snapshotter.Snapshot)

	req := httptest.NewRequest(http.MethodGet, "/local/combat-target/MkmkSura", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected status %d, got %d", http.StatusNotFound, rec.Code)
	}
	if snapshotter.calls != 1 || snapshotter.lastName != "MkmkSura" {
		t.Fatalf("expected combat-target snapshotter call for MkmkSura, got calls=%d name=%q", snapshotter.calls, snapshotter.lastName)
	}
}

func TestLocalInventoryEndpointReturnsJSONSnapshotForLoopbackGet(t *testing.T) {
	snapshotter := &stubNamedSnapshotter{snapshots: map[string]any{"MkmkSura": map[string]any{"name": "MkmkSura", "inventory": []map[string]any{{"id": uint64(11), "vnum": uint32(50501), "count": uint16(2), "slot": uint16(5)}}}}}
	mux := RegisterLocalInventoryEndpoint(NewPprofMux("gamed"), snapshotter.Snapshot)

	req := httptest.NewRequest(http.MethodGet, "/local/inventory/MkmkSura", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, rec.Code)
	}
	if snapshotter.calls != 1 || snapshotter.lastName != "MkmkSura" {
		t.Fatalf("expected inventory snapshotter call for MkmkSura, got calls=%d name=%q", snapshotter.calls, snapshotter.lastName)
	}
	if contentType := rec.Header().Get("Content-Type"); !strings.Contains(contentType, "application/json") {
		t.Fatalf("expected application/json content type, got %q", contentType)
	}
	body, err := io.ReadAll(rec.Body)
	if err != nil {
		t.Fatalf("read response body: %v", err)
	}
	if !strings.Contains(string(body), `"name":"MkmkSura"`) || !strings.Contains(string(body), `"slot":5`) || !strings.Contains(string(body), `"vnum":50501`) {
		t.Fatalf("unexpected JSON response body %q", string(body))
	}
}

func TestLocalInventoryEndpointRejectsNonLoopbackRemoteAddr(t *testing.T) {
	snapshotter := &stubNamedSnapshotter{}
	mux := RegisterLocalInventoryEndpoint(NewPprofMux("gamed"), snapshotter.Snapshot)

	req := httptest.NewRequest(http.MethodGet, "/local/inventory/MkmkSura", nil)
	req.RemoteAddr = "198.51.100.10:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected status %d, got %d", http.StatusForbidden, rec.Code)
	}
	if snapshotter.calls != 0 {
		t.Fatalf("expected inventory snapshotter not to be called, got %d calls", snapshotter.calls)
	}
}

func TestLocalInventoryEndpointRejectsUnknownCharacter(t *testing.T) {
	snapshotter := &stubNamedSnapshotter{snapshots: map[string]any{"Other": map[string]any{"name": "Other"}}}
	mux := RegisterLocalInventoryEndpoint(NewPprofMux("gamed"), snapshotter.Snapshot)

	req := httptest.NewRequest(http.MethodGet, "/local/inventory/MkmkSura", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected status %d, got %d", http.StatusNotFound, rec.Code)
	}
	if snapshotter.calls != 1 || snapshotter.lastName != "MkmkSura" {
		t.Fatalf("expected inventory snapshotter call for MkmkSura, got calls=%d name=%q", snapshotter.calls, snapshotter.lastName)
	}
}

func TestLocalInventoryEndpointRejectsWrongMethod(t *testing.T) {
	snapshotter := &stubNamedSnapshotter{}
	mux := RegisterLocalInventoryEndpoint(NewPprofMux("gamed"), snapshotter.Snapshot)

	req := httptest.NewRequest(http.MethodPost, "/local/inventory/MkmkSura", strings.NewReader("ignored"))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected status %d, got %d", http.StatusMethodNotAllowed, rec.Code)
	}
	if snapshotter.calls != 0 {
		t.Fatalf("expected inventory snapshotter not to be called, got %d calls", snapshotter.calls)
	}
}

func TestLocalInventoryEndpointDecodesEscapedCharacterName(t *testing.T) {
	snapshotter := &stubNamedSnapshotter{snapshots: map[string]any{"Mkmk Sura": map[string]any{"name": "Mkmk Sura", "inventory": []map[string]any{{"slot": uint16(5)}}}}}
	mux := RegisterLocalInventoryEndpoint(NewPprofMux("gamed"), snapshotter.Snapshot)

	req := httptest.NewRequest(http.MethodGet, "/local/inventory/Mkmk%20Sura", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, rec.Code)
	}
	if snapshotter.calls != 1 || snapshotter.lastName != "Mkmk Sura" {
		t.Fatalf("expected decoded name Mkmk Sura, got calls=%d name=%q", snapshotter.calls, snapshotter.lastName)
	}
}

func TestLocalInventoryEndpointRejectsNamesContainingSlashes(t *testing.T) {
	snapshotter := &stubNamedSnapshotter{}
	mux := RegisterLocalInventoryEndpoint(NewPprofMux("gamed"), snapshotter.Snapshot)

	req := httptest.NewRequest(http.MethodGet, "/local/inventory/Mkmk%2FSura", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected status %d, got %d", http.StatusBadRequest, rec.Code)
	}
	if snapshotter.calls != 0 {
		t.Fatalf("expected inventory snapshotter not to be called, got %d calls", snapshotter.calls)
	}
}

func TestLocalEquipmentEndpointReturnsJSONSnapshotForLoopbackGet(t *testing.T) {
	snapshotter := &stubNamedSnapshotter{snapshots: map[string]any{"MkmkSura": map[string]any{"name": "MkmkSura", "equipment": []map[string]any{{"id": uint64(21), "vnum": uint32(19), "count": uint16(1), "equip_slot": "weapon"}}}}}
	mux := RegisterLocalEquipmentEndpoint(NewPprofMux("gamed"), snapshotter.Snapshot)

	req := httptest.NewRequest(http.MethodGet, "/local/equipment/MkmkSura", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, rec.Code)
	}
	if snapshotter.calls != 1 || snapshotter.lastName != "MkmkSura" {
		t.Fatalf("expected equipment snapshotter call for MkmkSura, got calls=%d name=%q", snapshotter.calls, snapshotter.lastName)
	}
	body, err := io.ReadAll(rec.Body)
	if err != nil {
		t.Fatalf("read response body: %v", err)
	}
	if !strings.Contains(string(body), `"equip_slot":"weapon"`) || !strings.Contains(string(body), `"vnum":19`) {
		t.Fatalf("unexpected JSON response body %q", string(body))
	}
}

func TestLocalCurrencyEndpointReturnsJSONSnapshotForLoopbackGet(t *testing.T) {
	snapshotter := &stubNamedSnapshotter{snapshots: map[string]any{"MkmkSura": map[string]any{"name": "MkmkSura", "gold": uint64(123456)}}}
	mux := RegisterLocalCurrencyEndpoint(NewPprofMux("gamed"), snapshotter.Snapshot)

	req := httptest.NewRequest(http.MethodGet, "/local/currency/MkmkSura", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, rec.Code)
	}
	if snapshotter.calls != 1 || snapshotter.lastName != "MkmkSura" {
		t.Fatalf("expected currency snapshotter call for MkmkSura, got calls=%d name=%q", snapshotter.calls, snapshotter.lastName)
	}
	body, err := io.ReadAll(rec.Body)
	if err != nil {
		t.Fatalf("read response body: %v", err)
	}
	if !strings.Contains(string(body), `"gold":123456`) {
		t.Fatalf("unexpected JSON response body %q", string(body))
	}
}

func TestLocalMapsEndpointReturnsJSONSnapshotForLoopbackGet(t *testing.T) {
	snapshotter := &stubMapOccupancySnapshotter{snapshots: []map[string]any{
		{"map_index": uint32(1), "character_count": 1, "characters": []map[string]any{{"name": "Zulu"}}},
		{"map_index": uint32(42), "character_count": 2, "characters": []map[string]any{{"name": "Alpha"}, {"name": "PeerTwo"}}, "spawn_group_count": 1, "spawn_groups": []map[string]any{{"name": "PracticeMobAlpha", "spawn_group_ref": "practice.mob_alpha"}}},
	}}
	mux := NewPprofMuxWithLocalRuntimeIntrospection("gamed", nil, nil, nil, nil, nil, nil, snapshotter.MapOccupancy)

	req := httptest.NewRequest(http.MethodGet, "/local/maps", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, rec.Code)
	}
	if snapshotter.calls != 1 {
		t.Fatalf("expected map snapshotter to be called once, got %d calls", snapshotter.calls)
	}
	if contentType := rec.Header().Get("Content-Type"); !strings.Contains(contentType, "application/json") {
		t.Fatalf("expected application/json content type, got %q", contentType)
	}
	body, err := io.ReadAll(rec.Body)
	if err != nil {
		t.Fatalf("read response body: %v", err)
	}
	response := string(body)
	if !strings.Contains(response, `"map_index":42`) || !strings.Contains(response, `"character_count":2`) || !strings.Contains(response, `"name":"PeerTwo"`) || !strings.Contains(response, `"spawn_group_count":1`) || !strings.Contains(response, `"spawn_group_ref":"practice.mob_alpha"`) {
		t.Fatalf("unexpected JSON response body %q", response)
	}
}

func TestLocalMapsEndpointRejectsNonLoopbackRemoteAddr(t *testing.T) {
	snapshotter := &stubMapOccupancySnapshotter{}
	mux := NewPprofMuxWithLocalRuntimeIntrospection("gamed", nil, nil, nil, nil, nil, nil, snapshotter.MapOccupancy)

	req := httptest.NewRequest(http.MethodGet, "/local/maps", nil)
	req.RemoteAddr = "198.51.100.10:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected status %d, got %d", http.StatusForbidden, rec.Code)
	}
	if snapshotter.calls != 0 {
		t.Fatalf("expected map snapshotter not to be called, got %d calls", snapshotter.calls)
	}
}

func TestLocalMapsEndpointRejectsWrongMethod(t *testing.T) {
	snapshotter := &stubMapOccupancySnapshotter{}
	mux := NewPprofMuxWithLocalRuntimeIntrospection("gamed", nil, nil, nil, nil, nil, nil, snapshotter.MapOccupancy)

	req := httptest.NewRequest(http.MethodPost, "/local/maps", strings.NewReader("ignored"))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected status %d, got %d", http.StatusMethodNotAllowed, rec.Code)
	}
	if snapshotter.calls != 0 {
		t.Fatalf("expected map snapshotter not to be called, got %d calls", snapshotter.calls)
	}
}

func TestLocalGroundItemsEndpointReturnsJSONSnapshotForLoopbackGet(t *testing.T) {
	snapshotter := &stubListSnapshotter{snapshots: []map[string]any{{"vid": uint32(0x0700002c), "vnum": uint32(3001), "count": uint16(2), "owner_name": "GroundSnapshotOwner", "map_index": uint32(1), "x": int32(1200), "y": int32(2200)}, {"vid": uint32(0x0700002d), "gold_amount": uint32(250), "owner_name": "GroundSnapshotOwner", "map_index": uint32(1), "x": int32(1200), "y": int32(2200)}}}
	mux := RegisterLocalGroundItemsEndpoint(NewPprofMux("gamed"), snapshotter.Snapshot)

	req := httptest.NewRequest(http.MethodGet, "/local/ground-items", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, rec.Code)
	}
	if snapshotter.calls != 1 {
		t.Fatalf("expected ground item snapshotter to be called once, got %d calls", snapshotter.calls)
	}
	if contentType := rec.Header().Get("Content-Type"); !strings.Contains(contentType, "application/json") {
		t.Fatalf("expected application/json content type, got %q", contentType)
	}
	body, err := io.ReadAll(rec.Body)
	if err != nil {
		t.Fatalf("read response body: %v", err)
	}
	if !strings.Contains(string(body), `"vid":117440556`) || !strings.Contains(string(body), `"gold_amount":250`) || !strings.Contains(string(body), `"owner_name":"GroundSnapshotOwner"`) {
		t.Fatalf("unexpected JSON response body %q", string(body))
	}
}

func TestLocalGroundItemsEndpointRejectsNonLoopbackRemoteAddr(t *testing.T) {
	snapshotter := &stubListSnapshotter{}
	mux := RegisterLocalGroundItemsEndpoint(NewPprofMux("gamed"), snapshotter.Snapshot)

	req := httptest.NewRequest(http.MethodGet, "/local/ground-items", nil)
	req.RemoteAddr = "198.51.100.10:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected status %d, got %d", http.StatusForbidden, rec.Code)
	}
	if snapshotter.calls != 0 {
		t.Fatalf("expected ground item snapshotter not to be called, got %d calls", snapshotter.calls)
	}
}

func TestLocalGroundItemsEndpointRejectsWrongMethod(t *testing.T) {
	snapshotter := &stubListSnapshotter{}
	mux := RegisterLocalGroundItemsEndpoint(NewPprofMux("gamed"), snapshotter.Snapshot)

	req := httptest.NewRequest(http.MethodPost, "/local/ground-items", strings.NewReader("ignored"))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected status %d, got %d", http.StatusMethodNotAllowed, rec.Code)
	}
	if snapshotter.calls != 0 {
		t.Fatalf("expected ground item snapshotter not to be called, got %d calls", snapshotter.calls)
	}
}

func TestLocalMapGroundItemsEndpointReturnsJSONSnapshotForLoopbackGet(t *testing.T) {
	lookup := &stubMapGroundItemsLookup{snapshots: []map[string]any{{"vid": uint32(0x07000034), "vnum": uint32(3004), "count": uint16(2), "owner_name": "MapGroundOwner", "map_index": uint32(42), "x": int32(1200), "y": int32(2200)}}}
	mux := RegisterLocalMapGroundItemsEndpoint(NewPprofMux("gamed"), lookup.MapGroundItems)

	req := httptest.NewRequest(http.MethodGet, "/local/maps/42/ground-items", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, rec.Code)
	}
	if lookup.calls != 1 || lookup.lastMapIndex != 42 {
		t.Fatalf("expected map ground lookup for map 42, got calls=%d map=%d", lookup.calls, lookup.lastMapIndex)
	}
	if contentType := rec.Header().Get("Content-Type"); !strings.Contains(contentType, "application/json") {
		t.Fatalf("expected application/json content type, got %q", contentType)
	}
	body, err := io.ReadAll(rec.Body)
	if err != nil {
		t.Fatalf("read response body: %v", err)
	}
	if !strings.Contains(string(body), `"vid":117440564`) || !strings.Contains(string(body), `"vnum":3004`) || !strings.Contains(string(body), `"owner_name":"MapGroundOwner"`) {
		t.Fatalf("unexpected JSON response body %q", string(body))
	}
}

func TestLocalMapGroundItemsEndpointRejectsInvalidMapIndex(t *testing.T) {
	lookup := &stubMapGroundItemsLookup{}
	mux := RegisterLocalMapGroundItemsEndpoint(NewPprofMux("gamed"), lookup.MapGroundItems)

	req := httptest.NewRequest(http.MethodGet, "/local/maps/not-a-map/ground-items", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected status %d, got %d", http.StatusBadRequest, rec.Code)
	}
	if lookup.calls != 0 {
		t.Fatalf("expected map ground lookup not to be called, got %d calls", lookup.calls)
	}
}

func TestLocalMapGroundItemsEndpointRejectsNonLoopbackRemoteAddr(t *testing.T) {
	lookup := &stubMapGroundItemsLookup{}
	mux := RegisterLocalMapGroundItemsEndpoint(NewPprofMux("gamed"), lookup.MapGroundItems)

	req := httptest.NewRequest(http.MethodGet, "/local/maps/42/ground-items", nil)
	req.RemoteAddr = "198.51.100.10:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected status %d, got %d", http.StatusForbidden, rec.Code)
	}
	if lookup.calls != 0 {
		t.Fatalf("expected map ground lookup not to be called, got %d calls", lookup.calls)
	}
}

func TestLocalMapGroundItemsEndpointRejectsWrongMethod(t *testing.T) {
	lookup := &stubMapGroundItemsLookup{}
	mux := RegisterLocalMapGroundItemsEndpoint(NewPprofMux("gamed"), lookup.MapGroundItems)

	req := httptest.NewRequest(http.MethodPost, "/local/maps/42/ground-items", strings.NewReader("ignored"))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected status %d, got %d", http.StatusMethodNotAllowed, rec.Code)
	}
	if lookup.calls != 0 {
		t.Fatalf("expected map ground lookup not to be called, got %d calls", lookup.calls)
	}
}

func TestLocalMapGroundItemsEndpointReturnsNotFoundForMissingMap(t *testing.T) {
	lookup := &stubMapGroundItemsLookup{ok: false}
	mux := RegisterLocalMapGroundItemsEndpoint(NewPprofMux("gamed"), lookup.MapGroundItems)

	req := httptest.NewRequest(http.MethodGet, "/local/maps/777/ground-items", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected status %d, got %d", http.StatusNotFound, rec.Code)
	}
	if lookup.calls != 1 || lookup.lastMapIndex != 777 {
		t.Fatalf("expected map ground lookup for missing map 777, got calls=%d map=%d", lookup.calls, lookup.lastMapIndex)
	}
}

func TestLocalStaticActorsEndpointReturnsJSONSnapshotForLoopbackGet(t *testing.T) {
	snapshotter := &stubStaticActorSnapshotter{actors: []map[string]any{{"entity_id": uint64(2), "name": "Blacksmith", "map_index": uint32(42), "x": int32(1900), "y": int32(3000), "race_num": uint32(20301)}, {"entity_id": uint64(1), "name": "VillageGuard", "map_index": uint32(42), "x": int32(1700), "y": int32(2800), "race_num": uint32(20300)}}}
	mux := RegisterLocalStaticActorEndpoints(NewPprofMux("gamed"), snapshotter.StaticActors, nil)

	req := httptest.NewRequest(http.MethodGet, "/local/static-actors", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, rec.Code)
	}
	if snapshotter.calls != 1 {
		t.Fatalf("expected static actor snapshotter to be called once, got %d calls", snapshotter.calls)
	}
	if contentType := rec.Header().Get("Content-Type"); !strings.Contains(contentType, "application/json") {
		t.Fatalf("expected application/json content type, got %q", contentType)
	}
	body, err := io.ReadAll(rec.Body)
	if err != nil {
		t.Fatalf("read response body: %v", err)
	}
	if !strings.Contains(string(body), `"name":"Blacksmith"`) || !strings.Contains(string(body), `"race_num":20300`) {
		t.Fatalf("unexpected JSON response body %q", string(body))
	}
}

func TestLocalStaticActorLookupAndBackupRoutesCoexist(t *testing.T) {
	mux := RegisterLocalStaticActorLookupAndMutationEndpoints(NewPprofMux("gamed"),
		func(id uint64) (any, bool) {
			if id != 44 {
				return nil, false
			}
			return map[string]any{"entity_id": id}, true
		},
		func(uint64) (any, bool) { return nil, false },
		func(uint64, string, uint32, int32, int32, uint32, string, string, string) (any, bool) {
			return nil, false
		},
	)
	RegisterLocalStaticActorStoreBackupEndpoint(mux, func(string) (any, error) {
		t.Fatal("invalid backup request reached callback")
		return nil, nil
	})
	for _, tc := range []struct {
		method, path string
		want         int
	}{
		{http.MethodGet, "/local/static-actors/44", http.StatusOK},
		{http.MethodPost, "/local/static-actors/not-a-number", http.StatusMethodNotAllowed},
		{http.MethodPost, "/local/static-actors/backup", http.StatusBadRequest},
		{http.MethodGet, "/local/static-actors/backup", http.StatusMethodNotAllowed},
	} {
		req := httptest.NewRequest(tc.method, tc.path, nil)
		req.RemoteAddr = "127.0.0.1:12345"
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != tc.want {
			t.Errorf("%s %s: status %d, want %d", tc.method, tc.path, rec.Code, tc.want)
		}
	}
}

func TestLocalStaticActorEndpointReturnsJSONSnapshotForLoopbackGet(t *testing.T) {
	lookup := &stubStaticActorLookup{actors: map[uint64]any{7: map[string]any{"entity_id": uint64(7), "name": "TrainingDummy", "map_index": uint32(42), "x": int32(1700), "y": int32(2800), "race_num": uint32(20350), "dead": true}}}
	mux := RegisterLocalStaticActorEndpoint(NewPprofMux("gamed"), lookup.StaticActor)

	req := httptest.NewRequest(http.MethodGet, "/local/static-actors/7", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, rec.Code)
	}
	if lookup.calls != 1 || lookup.lastEntityID != 7 {
		t.Fatalf("expected static actor lookup for entity 7, got calls=%d entity_id=%d", lookup.calls, lookup.lastEntityID)
	}
	if contentType := rec.Header().Get("Content-Type"); !strings.Contains(contentType, "application/json") {
		t.Fatalf("expected application/json content type, got %q", contentType)
	}
	body, err := io.ReadAll(rec.Body)
	if err != nil {
		t.Fatalf("read response body: %v", err)
	}
	if !strings.Contains(string(body), `"entity_id":7`) || !strings.Contains(string(body), `"name":"TrainingDummy"`) || !strings.Contains(string(body), `"dead":true`) {
		t.Fatalf("unexpected JSON response body %q", string(body))
	}
}

func TestLocalStaticActorEndpointRejectsInvalidEntityID(t *testing.T) {
	lookup := &stubStaticActorLookup{}
	mux := RegisterLocalStaticActorEndpoint(NewPprofMux("gamed"), lookup.StaticActor)

	req := httptest.NewRequest(http.MethodGet, "/local/static-actors/not-a-number", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected status %d, got %d", http.StatusBadRequest, rec.Code)
	}
	if lookup.calls != 0 {
		t.Fatalf("expected static actor lookup not to be called, got %d calls", lookup.calls)
	}
}

func TestLocalStaticActorEndpointReturnsNotFoundForMissingActor(t *testing.T) {
	lookup := &stubStaticActorLookup{}
	mux := RegisterLocalStaticActorEndpoint(NewPprofMux("gamed"), lookup.StaticActor)

	req := httptest.NewRequest(http.MethodGet, "/local/static-actors/7", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected status %d, got %d", http.StatusNotFound, rec.Code)
	}
	if lookup.calls != 1 || lookup.lastEntityID != 7 {
		t.Fatalf("expected static actor lookup for missing entity 7, got calls=%d entity_id=%d", lookup.calls, lookup.lastEntityID)
	}
}

func TestLocalStaticActorEndpointRejectsNonLoopbackRemoteAddr(t *testing.T) {
	lookup := &stubStaticActorLookup{actors: map[uint64]any{7: map[string]any{"entity_id": uint64(7)}}}
	mux := RegisterLocalStaticActorEndpoint(NewPprofMux("gamed"), lookup.StaticActor)

	req := httptest.NewRequest(http.MethodGet, "/local/static-actors/7", nil)
	req.RemoteAddr = "198.51.100.10:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected status %d, got %d", http.StatusForbidden, rec.Code)
	}
	if lookup.calls != 0 {
		t.Fatalf("expected static actor lookup not to be called, got %d calls", lookup.calls)
	}
}

func TestLocalStaticActorEndpointRejectsUnsupportedMethod(t *testing.T) {
	lookup := &stubStaticActorLookup{actors: map[uint64]any{7: map[string]any{"entity_id": uint64(7)}}}
	mux := RegisterLocalStaticActorEndpoint(NewPprofMux("gamed"), lookup.StaticActor)

	req := httptest.NewRequest(http.MethodPost, "/local/static-actors/7", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected status %d, got %d", http.StatusMethodNotAllowed, rec.Code)
	}
	if lookup.calls != 0 {
		t.Fatalf("expected static actor lookup not to be called, got %d calls", lookup.calls)
	}
}

func TestLocalStaticActorsEndpointRejectsNonLoopbackRemoteAddr(t *testing.T) {
	snapshotter := &stubStaticActorSnapshotter{}
	mux := RegisterLocalStaticActorEndpoints(NewPprofMux("gamed"), snapshotter.StaticActors, nil)

	req := httptest.NewRequest(http.MethodGet, "/local/static-actors", nil)
	req.RemoteAddr = "198.51.100.10:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected status %d, got %d", http.StatusForbidden, rec.Code)
	}
	if snapshotter.calls != 0 {
		t.Fatalf("expected static actor snapshotter not to be called, got %d calls", snapshotter.calls)
	}
}

func TestLocalVisibilityEndpointIncludesVisibleStaticActorsForLoopbackGet(t *testing.T) {
	visibility := &stubCharacterVisibilitySnapshotter{snapshots: []worldruntime.CharacterVisibilitySnapshot{{
		ConnectedCharacterSnapshot: worldruntime.ConnectedCharacterSnapshot{Name: "PeerOne", VID: 0x02040101, MapIndex: 42, X: 1700, Y: 2800, Empire: 2, GuildID: 10},
		VisiblePeers:               []worldruntime.ConnectedCharacterSnapshot{{Name: "PeerTwo", VID: 0x02040102, MapIndex: 42, X: 1900, Y: 2900, Empire: 2, GuildID: 10}},
		VisibleStaticActors:        []worldruntime.StaticActorSnapshot{{EntityID: 7, Name: "Blacksmith", MapIndex: 42, X: 1750, Y: 2850, RaceNum: 20300}},
		VisibleSpawnGroups:         []worldruntime.StaticActorSnapshot{{EntityID: 9, Name: "PracticeMob", MapIndex: 42, X: 1800, Y: 2900, RaceNum: 20350, CombatProfile: "practice_mob", SpawnGroupRef: "practice.mob"}},
	}}}
	mux := NewPprofMuxWithLocalRuntimeIntrospection("gamed", nil, nil, nil, nil, nil, visibility.CharacterVisibility, nil)

	req := httptest.NewRequest(http.MethodGet, "/local/visibility", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, rec.Code)
	}
	if visibility.calls != 1 {
		t.Fatalf("expected visibility snapshotter to be called once, got %d calls", visibility.calls)
	}
	body, err := io.ReadAll(rec.Body)
	if err != nil {
		t.Fatalf("read response body: %v", err)
	}
	if !strings.Contains(string(body), `"visible_static_actors"`) || !strings.Contains(string(body), `"name":"Blacksmith"`) || !strings.Contains(string(body), `"entity_id":7`) {
		t.Fatalf("unexpected visibility JSON response body %q", string(body))
	}
	if !strings.Contains(string(body), `"visible_spawn_groups"`) || !strings.Contains(string(body), `"name":"PracticeMob"`) || !strings.Contains(string(body), `"spawn_group_ref":"practice.mob"`) {
		t.Fatalf("expected visible spawn-group subset in visibility JSON response body %q", string(body))
	}
}

func TestLocalStaticActorsEndpointRegistersActorForLoopbackPost(t *testing.T) {
	registrar := &stubStaticActorRegistrar{registered: true, actor: map[string]any{"entity_id": uint64(1), "name": "VillageGuard", "map_index": uint32(42), "x": int32(1700), "y": int32(2800), "race_num": uint32(20300)}}
	mux := RegisterLocalStaticActorEndpoints(NewPprofMux("gamed"), nil, registrar.RegisterStaticActor)

	req := httptest.NewRequest(http.MethodPost, "/local/static-actors", strings.NewReader(`{"name":"VillageGuard","map_index":42,"x":1700,"y":2800,"race_num":20300}`))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, rec.Code)
	}
	if registrar.calls != 1 || registrar.lastName != "VillageGuard" || registrar.lastMapIndex != 42 || registrar.lastX != 1700 || registrar.lastY != 2800 || registrar.lastRaceNum != 20300 || registrar.lastInteractionKind != "" || registrar.lastInteractionRef != "" {
		t.Fatalf("unexpected static actor registrar call state: %+v", registrar)
	}
	if contentType := rec.Header().Get("Content-Type"); !strings.Contains(contentType, "application/json") {
		t.Fatalf("expected application/json content type, got %q", contentType)
	}
	body, err := io.ReadAll(rec.Body)
	if err != nil {
		t.Fatalf("read response body: %v", err)
	}
	if !strings.Contains(string(body), `"entity_id":1`) || !strings.Contains(string(body), `"name":"VillageGuard"`) {
		t.Fatalf("unexpected JSON response body %q", string(body))
	}
}

func TestLocalStaticActorsEndpointRegistersActorWithInteractionMetadataForLoopbackPost(t *testing.T) {
	registrar := &stubStaticActorRegistrar{registered: true, actor: map[string]any{"entity_id": uint64(1), "name": "VillageGuard", "map_index": uint32(42), "x": int32(1700), "y": int32(2800), "race_num": uint32(20300), "interaction_kind": "talk", "interaction_ref": "npc:village_guard"}}
	mux := RegisterLocalStaticActorEndpoints(NewPprofMux("gamed"), nil, registrar.RegisterStaticActor)

	req := httptest.NewRequest(http.MethodPost, "/local/static-actors", strings.NewReader(`{"name":"VillageGuard","map_index":42,"x":1700,"y":2800,"race_num":20300,"interaction_kind":"talk","interaction_ref":"npc:village_guard"}`))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, rec.Code)
	}
	if registrar.calls != 1 || registrar.lastInteractionKind != "talk" || registrar.lastInteractionRef != "npc:village_guard" {
		t.Fatalf("expected interaction metadata to reach static actor registrar, got %+v", registrar)
	}
	body, err := io.ReadAll(rec.Body)
	if err != nil {
		t.Fatalf("read response body: %v", err)
	}
	if !strings.Contains(string(body), `"interaction_kind":"talk"`) || !strings.Contains(string(body), `"interaction_ref":"npc:village_guard"`) {
		t.Fatalf("unexpected JSON response body %q", string(body))
	}
}

func TestLocalStaticActorsEndpointRejectsUnsupportedInteractionKind(t *testing.T) {
	registrar := &stubStaticActorRegistrar{registered: true}
	mux := RegisterLocalStaticActorEndpoints(NewPprofMux("gamed"), nil, registrar.RegisterStaticActor)

	req := httptest.NewRequest(http.MethodPost, "/local/static-actors", strings.NewReader(`{"name":"QuestMarker","map_index":42,"x":1700,"y":2800,"race_num":20300,"interaction_kind":"quest","interaction_ref":"quest:first_steps"}`))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected status %d, got %d", http.StatusBadRequest, rec.Code)
	}
	if registrar.calls != 0 {
		t.Fatalf("expected static actor registrar not to be called, got %d calls", registrar.calls)
	}
}

func TestLocalStaticActorsEndpointRegistersActorWithCombatProfileForLoopbackPost(t *testing.T) {
	registrar := &stubStaticActorRegistrar{registered: true, actor: map[string]any{"entity_id": uint64(1), "name": "TrainingDummy", "map_index": uint32(42), "x": int32(1700), "y": int32(2800), "race_num": uint32(20350), "combat_profile": "training_dummy"}}
	mux := RegisterLocalStaticActorEndpoints(NewPprofMux("gamed"), nil, registrar.RegisterStaticActor)

	req := httptest.NewRequest(http.MethodPost, "/local/static-actors", strings.NewReader(`{"name":"TrainingDummy","map_index":42,"x":1700,"y":2800,"race_num":20350,"combat_profile":"training_dummy"}`))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, rec.Code)
	}
	if registrar.calls != 1 || registrar.lastCombatProfile != "training_dummy" {
		t.Fatalf("expected combat profile to reach static actor registrar, got %+v", registrar)
	}
	body, err := io.ReadAll(rec.Body)
	if err != nil {
		t.Fatalf("read response body: %v", err)
	}
	if !strings.Contains(string(body), `"combat_profile":"training_dummy"`) {
		t.Fatalf("unexpected JSON response body %q", string(body))
	}
}

func TestLocalStaticActorsEndpointRejectsInvalidSeedBody(t *testing.T) {
	registrar := &stubStaticActorRegistrar{registered: true}
	mux := RegisterLocalStaticActorEndpoints(NewPprofMux("gamed"), nil, registrar.RegisterStaticActor)

	req := httptest.NewRequest(http.MethodPost, "/local/static-actors", strings.NewReader(`{"name":"VillageGuard","map_index":0,"x":1700,"y":2800,"race_num":20300}`))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected status %d, got %d", http.StatusBadRequest, rec.Code)
	}
	if registrar.calls != 0 {
		t.Fatalf("expected static actor registrar not to be called, got %d calls", registrar.calls)
	}
}

func TestLocalStaticActorsEndpointRejectsNULNameBeforeCallback(t *testing.T) {
	registrar := &stubStaticActorRegistrar{registered: true}
	mux := RegisterLocalStaticActorEndpoints(NewPprofMux("gamed"), nil, registrar.RegisterStaticActor)

	req := httptest.NewRequest(http.MethodPost, "/local/static-actors", strings.NewReader(`{"name":"Visible\u0000Hidden","map_index":42,"x":1700,"y":2800,"race_num":20300}`))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected status %d, got %d", http.StatusBadRequest, rec.Code)
	}
	if registrar.calls != 0 {
		t.Fatalf("expected static actor registrar not to be called for NUL name, got %d calls", registrar.calls)
	}
}

func TestLocalStaticActorsEndpointRejectsInvalidUTF8NameBeforeCallback(t *testing.T) {
	registrar := &stubStaticActorRegistrar{registered: true}
	mux := RegisterLocalStaticActorEndpoints(NewPprofMux("gamed"), nil, registrar.RegisterStaticActor)

	body := []byte(`{"name":"Visible`)
	body = append(body, 0xff)
	body = append(body, []byte(`Hidden","map_index":42,"x":1700,"y":2800,"race_num":20300}`)...)
	req := httptest.NewRequest(http.MethodPost, "/local/static-actors", strings.NewReader(string(body)))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected status %d, got %d", http.StatusBadRequest, rec.Code)
	}
	if registrar.calls != 0 {
		t.Fatalf("expected static actor registrar not to be called for invalid UTF-8 name, got %d calls", registrar.calls)
	}
}

func TestLocalStaticActorsEndpointRejectsUnsupportedMethod(t *testing.T) {
	snapshotter := &stubStaticActorSnapshotter{}
	registrar := &stubStaticActorRegistrar{registered: true}
	mux := RegisterLocalStaticActorEndpoints(NewPprofMux("gamed"), snapshotter.StaticActors, registrar.RegisterStaticActor)

	req := httptest.NewRequest(http.MethodDelete, "/local/static-actors", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected status %d, got %d", http.StatusMethodNotAllowed, rec.Code)
	}
	if snapshotter.calls != 0 {
		t.Fatalf("expected static actor snapshotter not to be called, got %d calls", snapshotter.calls)
	}
	if registrar.calls != 0 {
		t.Fatalf("expected static actor registrar not to be called, got %d calls", registrar.calls)
	}
}

func TestLocalStaticActorUpdateEndpointUpdatesActorForLoopbackPatch(t *testing.T) {
	updater := &stubStaticActorUpdater{updated: true, actor: map[string]any{"entity_id": uint64(7), "name": "Merchant", "map_index": uint32(99), "x": int32(900), "y": int32(1200), "race_num": uint32(9001)}}
	mux := RegisterLocalStaticActorUpdateEndpoint(NewPprofMux("gamed"), updater.UpdateStaticActor)

	req := httptest.NewRequest(http.MethodPatch, "/local/static-actors/7", strings.NewReader(`{"name":"Merchant","map_index":99,"x":900,"y":1200,"race_num":9001}`))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, rec.Code)
	}
	if updater.calls != 1 || updater.lastEntityID != 7 || updater.lastName != "Merchant" || updater.lastMapIndex != 99 || updater.lastX != 900 || updater.lastY != 1200 || updater.lastRaceNum != 9001 || updater.lastInteractionKind != "" || updater.lastInteractionRef != "" {
		t.Fatalf("unexpected static actor updater call state: %+v", updater)
	}
	if contentType := rec.Header().Get("Content-Type"); !strings.Contains(contentType, "application/json") {
		t.Fatalf("expected application/json content type, got %q", contentType)
	}
	body, err := io.ReadAll(rec.Body)
	if err != nil {
		t.Fatalf("read response body: %v", err)
	}
	if !strings.Contains(string(body), `"entity_id":7`) || !strings.Contains(string(body), `"name":"Merchant"`) {
		t.Fatalf("unexpected JSON response body %q", string(body))
	}
}

func TestLocalStaticActorUpdateEndpointUpdatesInteractionMetadataForLoopbackPatch(t *testing.T) {
	updater := &stubStaticActorUpdater{updated: true, actor: map[string]any{"entity_id": uint64(7), "name": "Merchant", "map_index": uint32(99), "x": int32(900), "y": int32(1200), "race_num": uint32(9001), "interaction_kind": "info", "interaction_ref": "lore:merchant"}}
	mux := RegisterLocalStaticActorUpdateEndpoint(NewPprofMux("gamed"), updater.UpdateStaticActor)

	req := httptest.NewRequest(http.MethodPatch, "/local/static-actors/7", strings.NewReader(`{"name":"Merchant","map_index":99,"x":900,"y":1200,"race_num":9001,"interaction_kind":"info","interaction_ref":"lore:merchant"}`))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, rec.Code)
	}
	if updater.calls != 1 || updater.lastInteractionKind != "info" || updater.lastInteractionRef != "lore:merchant" {
		t.Fatalf("expected interaction metadata to reach static actor updater, got %+v", updater)
	}
	body, err := io.ReadAll(rec.Body)
	if err != nil {
		t.Fatalf("read response body: %v", err)
	}
	if !strings.Contains(string(body), `"interaction_kind":"info"`) || !strings.Contains(string(body), `"interaction_ref":"lore:merchant"`) {
		t.Fatalf("unexpected JSON response body %q", string(body))
	}
}

func TestLocalStaticActorUpdateEndpointRejectsUnsupportedInteractionKind(t *testing.T) {
	updater := &stubStaticActorUpdater{updated: true}
	mux := RegisterLocalStaticActorUpdateEndpoint(NewPprofMux("gamed"), updater.UpdateStaticActor)

	req := httptest.NewRequest(http.MethodPatch, "/local/static-actors/7", strings.NewReader(`{"name":"QuestMarker","map_index":42,"x":1700,"y":2800,"race_num":20300,"interaction_kind":"quest","interaction_ref":"quest:first_steps"}`))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected status %d, got %d", http.StatusBadRequest, rec.Code)
	}
	if updater.calls != 0 {
		t.Fatalf("expected static actor updater not to be called, got %d calls", updater.calls)
	}
}

func TestLocalStaticActorUpdateEndpointUpdatesCombatProfileForLoopbackPatch(t *testing.T) {
	updater := &stubStaticActorUpdater{updated: true, actor: map[string]any{"entity_id": uint64(7), "name": "TrainingDummy", "map_index": uint32(99), "x": int32(900), "y": int32(1200), "race_num": uint32(20350), "combat_profile": "training_dummy"}}
	mux := RegisterLocalStaticActorUpdateEndpoint(NewPprofMux("gamed"), updater.UpdateStaticActor)

	req := httptest.NewRequest(http.MethodPatch, "/local/static-actors/7", strings.NewReader(`{"name":"TrainingDummy","map_index":99,"x":900,"y":1200,"race_num":20350,"combat_profile":"training_dummy"}`))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, rec.Code)
	}
	if updater.calls != 1 || updater.lastCombatProfile != "training_dummy" {
		t.Fatalf("expected combat profile to reach static actor updater, got %+v", updater)
	}
	body, err := io.ReadAll(rec.Body)
	if err != nil {
		t.Fatalf("read response body: %v", err)
	}
	if !strings.Contains(string(body), `"combat_profile":"training_dummy"`) {
		t.Fatalf("unexpected JSON response body %q", string(body))
	}
}

func TestLocalStaticActorUpdateEndpointRejectsInvalidBody(t *testing.T) {
	updater := &stubStaticActorUpdater{updated: true}
	mux := RegisterLocalStaticActorUpdateEndpoint(NewPprofMux("gamed"), updater.UpdateStaticActor)

	req := httptest.NewRequest(http.MethodPatch, "/local/static-actors/7", strings.NewReader(`{"name":"Merchant","map_index":0,"x":900,"y":1200,"race_num":9001}`))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected status %d, got %d", http.StatusBadRequest, rec.Code)
	}
	if updater.calls != 0 {
		t.Fatalf("expected static actor updater not to be called, got %d calls", updater.calls)
	}
}

func TestLocalStaticActorUpdateEndpointRejectsNULNameBeforeCallback(t *testing.T) {
	updater := &stubStaticActorUpdater{updated: true}
	mux := RegisterLocalStaticActorUpdateEndpoint(NewPprofMux("gamed"), updater.UpdateStaticActor)

	req := httptest.NewRequest(http.MethodPatch, "/local/static-actors/7", strings.NewReader(`{"name":"Visible\u0000Hidden","map_index":99,"x":900,"y":1200,"race_num":9001}`))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected status %d, got %d", http.StatusBadRequest, rec.Code)
	}
	if updater.calls != 0 {
		t.Fatalf("expected static actor updater not to be called for NUL name, got %d calls", updater.calls)
	}
}

func TestLocalStaticActorUpdateEndpointRejectsInvalidUTF8NameBeforeCallback(t *testing.T) {
	updater := &stubStaticActorUpdater{updated: true}
	mux := RegisterLocalStaticActorUpdateEndpoint(NewPprofMux("gamed"), updater.UpdateStaticActor)

	body := []byte(`{"name":"Visible`)
	body = append(body, 0xff)
	body = append(body, []byte(`Hidden","map_index":99,"x":900,"y":1200,"race_num":9001}`)...)
	req := httptest.NewRequest(http.MethodPatch, "/local/static-actors/7", strings.NewReader(string(body)))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected status %d, got %d", http.StatusBadRequest, rec.Code)
	}
	if updater.calls != 0 {
		t.Fatalf("expected static actor updater not to be called for invalid UTF-8 name, got %d calls", updater.calls)
	}
}

func TestLocalStaticActorUpdateEndpointRejectsInvalidEntityID(t *testing.T) {
	updater := &stubStaticActorUpdater{updated: true}
	mux := RegisterLocalStaticActorUpdateEndpoint(NewPprofMux("gamed"), updater.UpdateStaticActor)

	req := httptest.NewRequest(http.MethodPatch, "/local/static-actors/not-a-number", strings.NewReader(`{"name":"Merchant","map_index":99,"x":900,"y":1200,"race_num":9001}`))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected status %d, got %d", http.StatusBadRequest, rec.Code)
	}
	if updater.calls != 0 {
		t.Fatalf("expected static actor updater not to be called, got %d calls", updater.calls)
	}
}

func TestLocalStaticActorUpdateEndpointReturnsNotFoundForUnknownActor(t *testing.T) {
	updater := &stubStaticActorUpdater{}
	mux := RegisterLocalStaticActorUpdateEndpoint(NewPprofMux("gamed"), updater.UpdateStaticActor)

	req := httptest.NewRequest(http.MethodPatch, "/local/static-actors/7", strings.NewReader(`{"name":"Merchant","map_index":99,"x":900,"y":1200,"race_num":9001}`))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected status %d, got %d", http.StatusNotFound, rec.Code)
	}
	if updater.calls != 1 || updater.lastEntityID != 7 {
		t.Fatalf("expected static actor updater to be called once for not-found path, got %+v", updater)
	}
}

func TestLocalStaticActorUpdateEndpointRejectsNonLoopbackRemoteAddr(t *testing.T) {
	updater := &stubStaticActorUpdater{updated: true}
	mux := RegisterLocalStaticActorUpdateEndpoint(NewPprofMux("gamed"), updater.UpdateStaticActor)

	req := httptest.NewRequest(http.MethodPatch, "/local/static-actors/7", strings.NewReader(`{"name":"Merchant","map_index":99,"x":900,"y":1200,"race_num":9001}`))
	req.RemoteAddr = "198.51.100.10:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected status %d, got %d", http.StatusForbidden, rec.Code)
	}
	if updater.calls != 0 {
		t.Fatalf("expected static actor updater not to be called, got %d calls", updater.calls)
	}
}

func TestLocalStaticActorUpdateEndpointRejectsUnsupportedMethod(t *testing.T) {
	updater := &stubStaticActorUpdater{updated: true}
	mux := RegisterLocalStaticActorUpdateEndpoint(NewPprofMux("gamed"), updater.UpdateStaticActor)

	req := httptest.NewRequest(http.MethodDelete, "/local/static-actors/7", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected status %d, got %d", http.StatusMethodNotAllowed, rec.Code)
	}
	if updater.calls != 0 {
		t.Fatalf("expected static actor updater not to be called, got %d calls", updater.calls)
	}
}

func TestLocalStaticActorDeleteEndpointRemovesActorForLoopbackDelete(t *testing.T) {
	remover := &stubStaticActorRemover{removed: true, actor: map[string]any{"entity_id": uint64(7), "name": "VillageGuard", "map_index": uint32(42), "x": int32(1700), "y": int32(2800), "race_num": uint32(20300)}}
	mux := RegisterLocalStaticActorDeleteEndpoint(NewPprofMux("gamed"), remover.RemoveStaticActor)

	req := httptest.NewRequest(http.MethodDelete, "/local/static-actors/7", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, rec.Code)
	}
	if remover.calls != 1 || remover.lastEntityID != 7 {
		t.Fatalf("unexpected static actor remover call state: %+v", remover)
	}
	if contentType := rec.Header().Get("Content-Type"); !strings.Contains(contentType, "application/json") {
		t.Fatalf("expected application/json content type, got %q", contentType)
	}
	body, err := io.ReadAll(rec.Body)
	if err != nil {
		t.Fatalf("read response body: %v", err)
	}
	if !strings.Contains(string(body), `"entity_id":7`) || !strings.Contains(string(body), `"name":"VillageGuard"`) {
		t.Fatalf("unexpected JSON response body %q", string(body))
	}
}

func TestLocalMigrationStatusEndpointReturnsDryRunPlanForLoopbackGet(t *testing.T) {
	planner := &stubMigrationStatusPlanner{plan: dbmigrations.Plan{
		CurrentVersion: 0,
		LatestVersion:  29,
		UpToDate:       false,
		Pending: []dbmigrations.PlanStep{
			{Version: 1, Name: "bootstrap_schema_migrations", Direction: dbmigrations.DirectionUp, Path: "0001_bootstrap_schema_migrations.up.sql", SHA256: expectedBootstrapMigrationStatusSHA256},
			{Version: 2, Name: "account_character_roster", Direction: dbmigrations.DirectionUp, Path: "0002_account_character_roster.up.sql", SHA256: expectedAccountCharacterRosterStatusSHA256},
			{Version: 3, Name: "character_item_state", Direction: dbmigrations.DirectionUp, Path: "0003_character_item_state.up.sql", SHA256: expectedCharacterItemStateStatusSHA256},
			{Version: 4, Name: "character_quest_state", Direction: dbmigrations.DirectionUp, Path: "0004_character_quest_state.up.sql", SHA256: expectedCharacterQuestStateStatusSHA256},
			{Version: 5, Name: "item_template_state", Direction: dbmigrations.DirectionUp, Path: "0005_item_template_state.up.sql", SHA256: expectedItemTemplateStateStatusSHA256},
			{Version: 6, Name: "item_template_safebox_reject_message", Direction: dbmigrations.DirectionUp, Path: "0006_item_template_safebox_reject_message.up.sql", SHA256: expectedItemTemplateSafeboxRejectStatusSHA256},
			{Version: 7, Name: "auth_login_ticket_handoff", Direction: dbmigrations.DirectionUp, Path: "0007_auth_login_ticket_handoff.up.sql", SHA256: expectedAuthLoginTicketHandoffStatusSHA256},
			{Version: 8, Name: "static_actor_content_state", Direction: dbmigrations.DirectionUp, Path: "0008_static_actor_content_state.up.sql", SHA256: expectedStaticActorContentStateStatusSHA256},
			{Version: 9, Name: "item_template_refine_info", Direction: dbmigrations.DirectionUp, Path: "0009_item_template_refine_info.up.sql", SHA256: expectedItemTemplateRefineInfoStatusSHA256},
			{Version: 10, Name: "bootstrap_ground_item_state", Direction: dbmigrations.DirectionUp, Path: "0010_bootstrap_ground_item_state.up.sql", SHA256: expectedBootstrapGroundItemStateStatusSHA256},
			{Version: 11, Name: "character_point_state", Direction: dbmigrations.DirectionUp, Path: "0011_character_point_state.up.sql", SHA256: expectedCharacterPointStateStatusSHA256},
			{Version: 12, Name: "static_actor_pve_interaction_state", Direction: dbmigrations.DirectionUp, Path: "0012_static_actor_pve_interaction_state.up.sql", SHA256: expectedStaticActorPVEInteractionStatusSHA256},
			{Version: 13, Name: "static_actor_combat_profile_state", Direction: dbmigrations.DirectionUp, Path: "0013_static_actor_combat_profile_state.up.sql", SHA256: expectedStaticActorCombatProfileStatusSHA256},
			{Version: 14, Name: "character_safebox_state", Direction: dbmigrations.DirectionUp, Path: "0014_character_safebox_state.up.sql", SHA256: expectedCharacterSafeboxStateStatusSHA256},
			{Version: 15, Name: "character_safebox_money", Direction: dbmigrations.DirectionUp, Path: "0015_character_safebox_money.up.sql", SHA256: expectedCharacterSafeboxMoneyStatusSHA256},
			{Version: 16, Name: "static_actor_combat_profile_chase_delay", Direction: dbmigrations.DirectionUp, Path: "0016_static_actor_combat_profile_chase_delay.up.sql", SHA256: expectedStaticActorCombatProfileChaseDelayStatusSHA256},
			{Version: 17, Name: "static_actor_combat_profile_return_delay", Direction: dbmigrations.DirectionUp, Path: "0017_static_actor_combat_profile_return_delay.up.sql", SHA256: expectedStaticActorCombatProfileReturnDelayStatusSHA256},
			{Version: 18, Name: "static_actor_combat_profile_homeward_delay", Direction: dbmigrations.DirectionUp, Path: "0018_static_actor_combat_profile_homeward_delay.up.sql", SHA256: expectedStaticActorCombatProfileHomewardDelayStatusSHA256},
			{Version: 19, Name: "static_actor_combat_profile_max_step", Direction: dbmigrations.DirectionUp, Path: "0019_static_actor_combat_profile_max_step.up.sql", SHA256: expectedStaticActorCombatProfileMaxStepStatusSHA256},
			{Version: 20, Name: "static_actor_combat_profile_reaction_delay", Direction: dbmigrations.DirectionUp, Path: "0020_static_actor_combat_profile_reaction_delay.up.sql", SHA256: expectedStaticActorCombatProfileReactionDelayStatusSHA256},
			{Version: 21, Name: "item_template_refine_keep_on_fail", Direction: dbmigrations.DirectionUp, Path: "0021_item_template_refine_keep_on_fail.up.sql", SHA256: expectedItemTemplateRefineKeepOnFailStatusSHA256},
			{Version: 22, Name: "item_template_refine_fail_result_vnum", Direction: dbmigrations.DirectionUp, Path: "0022_item_template_refine_fail_result_vnum.up.sql", SHA256: expectedItemTemplateRefineFailResultVnumStatusSHA256},
			{Version: 23, Name: "character_myshop_unit_prices", Direction: dbmigrations.DirectionUp, Path: "0023_character_myshop_unit_prices.up.sql", SHA256: expectedCharacterMyShopUnitPricesStatusSHA256},
			{Version: 24, Name: "character_item_instance_sockets", Direction: dbmigrations.DirectionUp, Path: "0024_character_item_instance_sockets.up.sql", SHA256: expectedCharacterItemInstanceSocketsStatusSHA256},
			{Version: 25, Name: "character_safebox_item_instance_sockets", Direction: dbmigrations.DirectionUp, Path: "0025_character_safebox_item_instance_sockets.up.sql", SHA256: expectedCharacterSafeboxItemInstanceSocketsStatusSHA256},
			{Version: 26, Name: "bootstrap_ground_item_instance_sockets", Direction: dbmigrations.DirectionUp, Path: "0026_bootstrap_ground_item_instance_sockets.up.sql", SHA256: expectedBootstrapGroundItemInstanceSocketsStatusSHA256},
			{Version: 27, Name: "character_item_instance_attributes", Direction: dbmigrations.DirectionUp, Path: "0027_character_item_instance_attributes.up.sql", SHA256: expectedCharacterItemInstanceAttributesStatusSHA256},
			{Version: 28, Name: "character_safebox_item_instance_attributes", Direction: dbmigrations.DirectionUp, Path: "0028_character_safebox_item_instance_attributes.up.sql", SHA256: expectedCharacterSafeboxItemInstanceAttributesStatusSHA256},
			{Version: 29, Name: "bootstrap_ground_item_instance_attributes", Direction: dbmigrations.DirectionUp, Path: "0029_bootstrap_ground_item_instance_attributes.up.sql", SHA256: expectedBootstrapGroundItemInstanceAttributesStatusSHA256},
		},
	}}
	mux := RegisterLocalMigrationStatusEndpoint(NewPprofMux("gamed"), planner.Plan)

	req := httptest.NewRequest(http.MethodGet, "/local/db/migrations/status", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, rec.Code)
	}
	if planner.calls != 1 {
		t.Fatalf("expected planner to be called once, got %d", planner.calls)
	}
	if contentType := rec.Header().Get("Content-Type"); !strings.Contains(contentType, "application/json") {
		t.Fatalf("expected application/json content type, got %q", contentType)
	}
	body := rec.Body.String()
	for _, want := range []string{`"current_version":0`, `"latest_version":29`, `"up_to_date":false`, `"direction":"up"`, `"path":"0001_bootstrap_schema_migrations.up.sql"`, `"sha256":"` + expectedBootstrapMigrationStatusSHA256 + `"`, `"path":"0002_account_character_roster.up.sql"`, `"sha256":"` + expectedAccountCharacterRosterStatusSHA256 + `"`, `"path":"0003_character_item_state.up.sql"`, `"sha256":"` + expectedCharacterItemStateStatusSHA256 + `"`, `"path":"0004_character_quest_state.up.sql"`, `"sha256":"` + expectedCharacterQuestStateStatusSHA256 + `"`, `"path":"0005_item_template_state.up.sql"`, `"sha256":"` + expectedItemTemplateStateStatusSHA256 + `"`, `"path":"0006_item_template_safebox_reject_message.up.sql"`, `"sha256":"` + expectedItemTemplateSafeboxRejectStatusSHA256 + `"`, `"path":"0007_auth_login_ticket_handoff.up.sql"`, `"sha256":"` + expectedAuthLoginTicketHandoffStatusSHA256 + `"`, `"path":"0008_static_actor_content_state.up.sql"`, `"sha256":"` + expectedStaticActorContentStateStatusSHA256 + `"`, `"path":"0009_item_template_refine_info.up.sql"`, `"sha256":"` + expectedItemTemplateRefineInfoStatusSHA256 + `"`, `"path":"0010_bootstrap_ground_item_state.up.sql"`, `"sha256":"` + expectedBootstrapGroundItemStateStatusSHA256 + `"`, `"path":"0011_character_point_state.up.sql"`, `"sha256":"` + expectedCharacterPointStateStatusSHA256 + `"`, `"path":"0012_static_actor_pve_interaction_state.up.sql"`, `"sha256":"` + expectedStaticActorPVEInteractionStatusSHA256 + `"`, `"path":"0013_static_actor_combat_profile_state.up.sql"`, `"sha256":"` + expectedStaticActorCombatProfileStatusSHA256 + `"`, `"path":"0014_character_safebox_state.up.sql"`, `"sha256":"` + expectedCharacterSafeboxStateStatusSHA256 + `"`, `"path":"0015_character_safebox_money.up.sql"`, `"sha256":"` + expectedCharacterSafeboxMoneyStatusSHA256 + `"`, `"path":"0016_static_actor_combat_profile_chase_delay.up.sql"`, `"sha256":"` + expectedStaticActorCombatProfileChaseDelayStatusSHA256 + `"`, `"path":"0017_static_actor_combat_profile_return_delay.up.sql"`, `"sha256":"` + expectedStaticActorCombatProfileReturnDelayStatusSHA256 + `"`, `"path":"0018_static_actor_combat_profile_homeward_delay.up.sql"`, `"sha256":"` + expectedStaticActorCombatProfileHomewardDelayStatusSHA256 + `"`, `"path":"0019_static_actor_combat_profile_max_step.up.sql"`, `"sha256":"` + expectedStaticActorCombatProfileMaxStepStatusSHA256 + `"`, `"path":"0020_static_actor_combat_profile_reaction_delay.up.sql"`, `"sha256":"` + expectedStaticActorCombatProfileReactionDelayStatusSHA256 + `"`, `"path":"0021_item_template_refine_keep_on_fail.up.sql"`, `"sha256":"` + expectedItemTemplateRefineKeepOnFailStatusSHA256 + `"`, `"path":"0022_item_template_refine_fail_result_vnum.up.sql"`, `"sha256":"` + expectedItemTemplateRefineFailResultVnumStatusSHA256 + `"`, `"path":"0023_character_myshop_unit_prices.up.sql"`, `"sha256":"` + expectedCharacterMyShopUnitPricesStatusSHA256 + `"`, `"path":"0024_character_item_instance_sockets.up.sql"`, `"sha256":"` + expectedCharacterItemInstanceSocketsStatusSHA256 + `"`, `"path":"0025_character_safebox_item_instance_sockets.up.sql"`, `"sha256":"` + expectedCharacterSafeboxItemInstanceSocketsStatusSHA256 + `"`, `"path":"0026_bootstrap_ground_item_instance_sockets.up.sql"`, `"sha256":"` + expectedBootstrapGroundItemInstanceSocketsStatusSHA256 + `"`, `"path":"0027_character_item_instance_attributes.up.sql"`, `"sha256":"` + expectedCharacterItemInstanceAttributesStatusSHA256 + `"`, `"path":"0028_character_safebox_item_instance_attributes.up.sql"`, `"sha256":"` + expectedCharacterSafeboxItemInstanceAttributesStatusSHA256 + `"`, `"path":"0029_bootstrap_ground_item_instance_attributes.up.sql"`, `"sha256":"` + expectedBootstrapGroundItemInstanceAttributesStatusSHA256 + `"`} {
		if !strings.Contains(body, want) {
			t.Fatalf("expected migration status body to contain %s, got %s", want, body)
		}
	}
	if strings.Contains(body, "CREATE TABLE") || strings.Contains(body, "UpSQL") {
		t.Fatalf("migration status endpoint must not expose executable SQL, got %s", body)
	}
}

func TestLocalMigrationCatalogEndpointReturnsMetadataOnlyCatalogForLoopbackGet(t *testing.T) {
	provider := &stubMigrationCatalogProvider{summary: dbmigrations.CatalogSummaryPayload{
		Format:        dbmigrations.CatalogSummaryFormat,
		LatestVersion: 2,
		Migrations: []dbmigrations.CatalogSummaryEntry{
			{Version: 1, Name: "bootstrap_schema_migrations", UpPath: "0001_bootstrap_schema_migrations.up.sql", DownPath: "0001_bootstrap_schema_migrations.down.sql", UpSHA256: expectedBootstrapMigrationStatusSHA256, DownSHA256: expectedBootstrapMigrationDownSHA256},
			{Version: 2, Name: "account_character_roster", UpPath: "0002_account_character_roster.up.sql", DownPath: "0002_account_character_roster.down.sql", UpSHA256: expectedAccountCharacterRosterStatusSHA256, DownSHA256: expectedAccountCharacterRosterDownSHA256},
		},
	}}
	mux := RegisterLocalMigrationCatalogEndpoint(NewPprofMux("gamed"), provider.Catalog)

	req := httptest.NewRequest(http.MethodGet, "/local/db/migrations/catalog", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, rec.Code)
	}
	if provider.calls != 1 {
		t.Fatalf("expected catalog provider to be called once, got %d", provider.calls)
	}
	if contentType := rec.Header().Get("Content-Type"); !strings.Contains(contentType, "application/json") {
		t.Fatalf("expected application/json content type, got %q", contentType)
	}
	body := rec.Body.String()
	for _, want := range []string{`"format":"go-metin2-migration-catalog-summary-v1"`, `"latest_version":2`, `"up_path":"0001_bootstrap_schema_migrations.up.sql"`, `"down_path":"0002_account_character_roster.down.sql"`, `"up_sha256":"` + expectedBootstrapMigrationStatusSHA256 + `"`, `"down_sha256":"` + expectedAccountCharacterRosterDownSHA256 + `"`} {
		if !strings.Contains(body, want) {
			t.Fatalf("expected catalog body to contain %s, got %s", want, body)
		}
	}
	if strings.Contains(body, "CREATE TABLE") || strings.Contains(body, "DROP TABLE") || strings.Contains(body, "UpSQL") || strings.Contains(body, "DownSQL") {
		t.Fatalf("migration catalog endpoint must not expose executable SQL, got %s", body)
	}
}

func TestLocalMigrationCatalogEndpointRejectsNonLoopbackRemoteAddr(t *testing.T) {
	provider := &stubMigrationCatalogProvider{summary: dbmigrations.CatalogSummaryPayload{LatestVersion: 1}}
	mux := RegisterLocalMigrationCatalogEndpoint(NewPprofMux("gamed"), provider.Catalog)

	req := httptest.NewRequest(http.MethodGet, "/local/db/migrations/catalog", nil)
	req.RemoteAddr = "198.51.100.10:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected status %d, got %d", http.StatusForbidden, rec.Code)
	}
	if provider.calls != 0 {
		t.Fatalf("expected catalog provider not to be called, got %d", provider.calls)
	}
}

func TestLocalMigrationCatalogEndpointRejectsWrongMethod(t *testing.T) {
	provider := &stubMigrationCatalogProvider{summary: dbmigrations.CatalogSummaryPayload{LatestVersion: 1}}
	mux := RegisterLocalMigrationCatalogEndpoint(NewPprofMux("gamed"), provider.Catalog)

	req := httptest.NewRequest(http.MethodPost, "/local/db/migrations/catalog", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected status %d, got %d", http.StatusMethodNotAllowed, rec.Code)
	}
	if provider.calls != 0 {
		t.Fatalf("expected catalog provider not to be called, got %d", provider.calls)
	}
}

func TestLocalMigrationCatalogEndpointReportsProviderFailure(t *testing.T) {
	provider := &stubMigrationCatalogProvider{err: errStubMigrationStatusInvalid}
	mux := RegisterLocalMigrationCatalogEndpoint(NewPprofMux("gamed"), provider.Catalog)

	req := httptest.NewRequest(http.MethodGet, "/local/db/migrations/catalog", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusConflict {
		t.Fatalf("expected status %d, got %d", http.StatusConflict, rec.Code)
	}
	if provider.calls != 1 {
		t.Fatalf("expected catalog provider to be called once, got %d", provider.calls)
	}
}

func TestLocalMigrationStatusEndpointRejectsNonLoopbackRemoteAddr(t *testing.T) {
	planner := &stubMigrationStatusPlanner{plan: dbmigrations.Plan{LatestVersion: 1}}
	mux := RegisterLocalMigrationStatusEndpoint(NewPprofMux("gamed"), planner.Plan)

	req := httptest.NewRequest(http.MethodGet, "/local/db/migrations/status", nil)
	req.RemoteAddr = "198.51.100.10:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected status %d, got %d", http.StatusForbidden, rec.Code)
	}
	if planner.calls != 0 {
		t.Fatalf("expected planner not to be called, got %d", planner.calls)
	}
}

func TestLocalMigrationStatusEndpointRejectsWrongMethod(t *testing.T) {
	planner := &stubMigrationStatusPlanner{plan: dbmigrations.Plan{LatestVersion: 1}}
	mux := RegisterLocalMigrationStatusEndpoint(NewPprofMux("gamed"), planner.Plan)

	req := httptest.NewRequest(http.MethodPost, "/local/db/migrations/status", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected status %d, got %d", http.StatusMethodNotAllowed, rec.Code)
	}
	if planner.calls != 0 {
		t.Fatalf("expected planner not to be called, got %d", planner.calls)
	}
}

func TestLocalMigrationStatusEndpointReportsPlannerFailure(t *testing.T) {
	planner := &stubMigrationStatusPlanner{err: errStubMigrationStatusInvalid}
	mux := RegisterLocalMigrationStatusEndpoint(NewPprofMux("gamed"), planner.Plan)

	req := httptest.NewRequest(http.MethodGet, "/local/db/migrations/status", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusConflict {
		t.Fatalf("expected status %d, got %d", http.StatusConflict, rec.Code)
	}
	if planner.calls != 1 {
		t.Fatalf("expected planner to be called once, got %d", planner.calls)
	}
}

func TestLocalMigrationPlanEndpointReturnsTargetPlanForLoopbackGet(t *testing.T) {
	planner := &stubMigrationTargetPlanner{plan: dbmigrations.Plan{
		CurrentVersion: 1,
		LatestVersion:  1,
		UpToDate:       false,
		Pending: []dbmigrations.PlanStep{
			{Version: 1, Name: "bootstrap_schema_migrations", Direction: dbmigrations.DirectionDown, Path: "0001_bootstrap_schema_migrations.down.sql", SHA256: "140e8ba3c7a1c89cd942c13ef40160c74df5619093fe8c287c69cb978dba822d"},
		},
	}}
	mux := RegisterLocalMigrationPlanEndpoint(NewPprofMux("gamed"), planner.PlanTarget)

	req := httptest.NewRequest(http.MethodGet, "/local/db/migrations/plan?target_version=0", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, rec.Code)
	}
	if planner.calls != 1 || planner.lastTarget != 0 {
		t.Fatalf("expected planner target 0 once, calls=%d target=%d", planner.calls, planner.lastTarget)
	}
	if contentType := rec.Header().Get("Content-Type"); !strings.Contains(contentType, "application/json") {
		t.Fatalf("expected application/json content type, got %q", contentType)
	}
	body := rec.Body.String()
	for _, want := range []string{`"current_version":1`, `"latest_version":1`, `"direction":"down"`, `"path":"0001_bootstrap_schema_migrations.down.sql"`, `"sha256":"140e8ba3c7a1c89cd942c13ef40160c74df5619093fe8c287c69cb978dba822d"`} {
		if !strings.Contains(body, want) {
			t.Fatalf("expected migration plan body to contain %s, got %s", want, body)
		}
	}
	if strings.Contains(body, "DROP TABLE") || strings.Contains(body, "DownSQL") {
		t.Fatalf("migration plan endpoint must not expose executable SQL, got %s", body)
	}
}

func TestLocalMigrationPlanEndpointRejectsNonLoopbackRemoteAddr(t *testing.T) {
	planner := &stubMigrationTargetPlanner{plan: dbmigrations.Plan{LatestVersion: 1}}
	mux := RegisterLocalMigrationPlanEndpoint(NewPprofMux("gamed"), planner.PlanTarget)

	req := httptest.NewRequest(http.MethodGet, "/local/db/migrations/plan?target_version=0", nil)
	req.RemoteAddr = "198.51.100.10:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected status %d, got %d", http.StatusForbidden, rec.Code)
	}
	if planner.calls != 0 {
		t.Fatalf("expected planner not to be called, got %d", planner.calls)
	}
}

func TestLocalMigrationPlanEndpointRejectsWrongMethod(t *testing.T) {
	planner := &stubMigrationTargetPlanner{plan: dbmigrations.Plan{LatestVersion: 1}}
	mux := RegisterLocalMigrationPlanEndpoint(NewPprofMux("gamed"), planner.PlanTarget)

	req := httptest.NewRequest(http.MethodPost, "/local/db/migrations/plan?target_version=0", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected status %d, got %d", http.StatusMethodNotAllowed, rec.Code)
	}
	if planner.calls != 0 {
		t.Fatalf("expected planner not to be called, got %d", planner.calls)
	}
}

func TestLocalMigrationPlanEndpointRejectsInvalidTargetQuery(t *testing.T) {
	for _, path := range []string{
		"/local/db/migrations/plan",
		"/local/db/migrations/plan?target_version=",
		"/local/db/migrations/plan?target_version=abc",
		"/local/db/migrations/plan?target_version=1&target_version=0",
	} {
		t.Run(path, func(t *testing.T) {
			planner := &stubMigrationTargetPlanner{plan: dbmigrations.Plan{LatestVersion: 1}}
			mux := RegisterLocalMigrationPlanEndpoint(NewPprofMux("gamed"), planner.PlanTarget)

			req := httptest.NewRequest(http.MethodGet, path, nil)
			req.RemoteAddr = "127.0.0.1:12345"
			rec := httptest.NewRecorder()

			mux.ServeHTTP(rec, req)

			if rec.Code != http.StatusBadRequest {
				t.Fatalf("expected status %d for %s, got %d", http.StatusBadRequest, path, rec.Code)
			}
			if planner.calls != 0 {
				t.Fatalf("expected planner not to be called, got %d", planner.calls)
			}
		})
	}
}

func TestLocalMigrationPlanEndpointReportsPlannerFailure(t *testing.T) {
	planner := &stubMigrationTargetPlanner{err: errStubMigrationStatusInvalid}
	mux := RegisterLocalMigrationPlanEndpoint(NewPprofMux("gamed"), planner.PlanTarget)

	req := httptest.NewRequest(http.MethodGet, "/local/db/migrations/plan?target_version=99", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusConflict {
		t.Fatalf("expected status %d, got %d", http.StatusConflict, rec.Code)
	}
	if planner.calls != 1 || planner.lastTarget != 99 {
		t.Fatalf("expected planner target 99 once, calls=%d target=%d", planner.calls, planner.lastTarget)
	}
}

func TestLocalMigrationLedgerSnapshotEndpointReturnsMetadataOnlySnapshotForLoopbackGet(t *testing.T) {
	snapshotter := &stubMigrationLedgerSnapshotter{snapshot: dbmigrations.LedgerSnapshot{
		Format: dbmigrations.LedgerSnapshotFormat,
		Entries: []dbmigrations.LedgerEntry{
			{Version: 1, Name: "bootstrap_schema_migrations", UpSHA256: strings.Repeat("a", 64)},
			{Version: 2, Name: "accounts", UpSHA256: strings.Repeat("b", 64)},
		},
	}}
	mux := RegisterLocalMigrationLedgerSnapshotEndpoint(NewPprofMux("gamed"), snapshotter.Snapshot)

	req := httptest.NewRequest(http.MethodGet, "/local/db/migrations/ledger-snapshot", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, rec.Code)
	}
	if snapshotter.calls != 1 {
		t.Fatalf("expected snapshotter to be called once, got %d", snapshotter.calls)
	}
	if contentType := rec.Header().Get("Content-Type"); !strings.Contains(contentType, "application/json") {
		t.Fatalf("expected application/json content type, got %q", contentType)
	}
	body := rec.Body.String()
	for _, want := range []string{`"format":"go-metin2-schema-migrations-ledger-v1"`, `"version":1`, `"name":"bootstrap_schema_migrations"`, `"up_sha256":"` + strings.Repeat("a", 64) + `"`, `"version":2`, `"name":"accounts"`} {
		if !strings.Contains(body, want) {
			t.Fatalf("expected ledger snapshot body to contain %s, got %s", want, body)
		}
	}
	if strings.Contains(body, "CREATE TABLE") || strings.Contains(body, "UpSQL") || strings.Contains(body, "DownSQL") {
		t.Fatalf("ledger snapshot endpoint must not expose executable SQL, got %s", body)
	}
}

func TestLocalMigrationLedgerSnapshotEndpointRejectsNonLoopbackRemoteAddr(t *testing.T) {
	snapshotter := &stubMigrationLedgerSnapshotter{snapshot: dbmigrations.LedgerSnapshot{Format: dbmigrations.LedgerSnapshotFormat, Entries: []dbmigrations.LedgerEntry{}}}
	mux := RegisterLocalMigrationLedgerSnapshotEndpoint(NewPprofMux("gamed"), snapshotter.Snapshot)

	req := httptest.NewRequest(http.MethodGet, "/local/db/migrations/ledger-snapshot", nil)
	req.RemoteAddr = "198.51.100.10:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected status %d, got %d", http.StatusForbidden, rec.Code)
	}
	if snapshotter.calls != 0 {
		t.Fatalf("expected snapshotter not to be called, got %d", snapshotter.calls)
	}
}

func TestLocalMigrationLedgerSnapshotEndpointRejectsWrongMethod(t *testing.T) {
	snapshotter := &stubMigrationLedgerSnapshotter{snapshot: dbmigrations.LedgerSnapshot{Format: dbmigrations.LedgerSnapshotFormat, Entries: []dbmigrations.LedgerEntry{}}}
	mux := RegisterLocalMigrationLedgerSnapshotEndpoint(NewPprofMux("gamed"), snapshotter.Snapshot)

	req := httptest.NewRequest(http.MethodPost, "/local/db/migrations/ledger-snapshot", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected status %d, got %d", http.StatusMethodNotAllowed, rec.Code)
	}
	if snapshotter.calls != 0 {
		t.Fatalf("expected snapshotter not to be called, got %d", snapshotter.calls)
	}
}

func TestLocalMigrationLedgerSnapshotEndpointReportsSnapshotFailure(t *testing.T) {
	snapshotter := &stubMigrationLedgerSnapshotter{err: errStubMigrationStatusInvalid}
	mux := RegisterLocalMigrationLedgerSnapshotEndpoint(NewPprofMux("gamed"), snapshotter.Snapshot)

	req := httptest.NewRequest(http.MethodGet, "/local/db/migrations/ledger-snapshot", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusConflict {
		t.Fatalf("expected status %d, got %d", http.StatusConflict, rec.Code)
	}
	if snapshotter.calls != 1 {
		t.Fatalf("expected snapshotter to be called once, got %d", snapshotter.calls)
	}
}

func TestLocalMigrationLedgerSnapshotPlanEndpointReturnsLoopbackPostPlan(t *testing.T) {
	planner := &stubMigrationSnapshotPlanner{plan: dbmigrations.Plan{
		CurrentVersion: 1,
		LatestVersion:  2,
		UpToDate:       false,
		Pending: []dbmigrations.PlanStep{
			{Version: 2, Name: "accounts", Direction: dbmigrations.DirectionUp, Path: "0002_accounts.up.sql", SHA256: strings.Repeat("b", 64)},
		},
	}}
	mux := RegisterLocalMigrationLedgerSnapshotPlanEndpoint(NewPprofMux("gamed"), planner.PlanSnapshot)
	body := `{"format":"go-metin2-schema-migrations-ledger-v1","entries":[{"version":1,"name":"bootstrap_schema_migrations","up_sha256":"` + strings.Repeat("a", 64) + `"}]}`

	req := httptest.NewRequest(http.MethodPost, "/local/db/migrations/plan-from-ledger-snapshot?target_version=2", strings.NewReader(body))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, rec.Code)
	}
	if planner.calls != 1 || planner.lastTarget != 2 {
		t.Fatalf("expected planner target 2 once, calls=%d target=%d", planner.calls, planner.lastTarget)
	}
	if planner.lastSnapshot.Format != dbmigrations.LedgerSnapshotFormat || len(planner.lastSnapshot.Entries) != 1 || planner.lastSnapshot.Entries[0].Version != 1 {
		t.Fatalf("unexpected decoded ledger snapshot: %#v", planner.lastSnapshot)
	}
	if contentType := rec.Header().Get("Content-Type"); !strings.Contains(contentType, "application/json") {
		t.Fatalf("expected application/json content type, got %q", contentType)
	}
	responseBody := rec.Body.String()
	for _, want := range []string{`"current_version":1`, `"latest_version":2`, `"direction":"up"`, `"path":"0002_accounts.up.sql"`, `"sha256":"` + strings.Repeat("b", 64) + `"`} {
		if !strings.Contains(responseBody, want) {
			t.Fatalf("expected snapshot plan body to contain %s, got %s", want, responseBody)
		}
	}
	if strings.Contains(responseBody, "CREATE TABLE") || strings.Contains(responseBody, "UpSQL") || strings.Contains(responseBody, "DownSQL") {
		t.Fatalf("snapshot plan endpoint must not expose executable SQL, got %s", responseBody)
	}
}

func TestLocalMigrationLedgerSnapshotPlanEndpointRejectsNonLoopbackRemoteAddr(t *testing.T) {
	planner := &stubMigrationSnapshotPlanner{}
	mux := RegisterLocalMigrationLedgerSnapshotPlanEndpoint(NewPprofMux("gamed"), planner.PlanSnapshot)

	req := httptest.NewRequest(http.MethodPost, "/local/db/migrations/plan-from-ledger-snapshot?target_version=0", strings.NewReader(`{"format":"go-metin2-schema-migrations-ledger-v1","entries":[]}`))
	req.RemoteAddr = "198.51.100.10:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected status %d, got %d", http.StatusForbidden, rec.Code)
	}
	if planner.calls != 0 {
		t.Fatalf("expected planner not to be called, got %d", planner.calls)
	}
}

func TestLocalMigrationLedgerSnapshotPlanEndpointRejectsWrongMethod(t *testing.T) {
	planner := &stubMigrationSnapshotPlanner{}
	mux := RegisterLocalMigrationLedgerSnapshotPlanEndpoint(NewPprofMux("gamed"), planner.PlanSnapshot)

	req := httptest.NewRequest(http.MethodGet, "/local/db/migrations/plan-from-ledger-snapshot?target_version=0", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected status %d, got %d", http.StatusMethodNotAllowed, rec.Code)
	}
	if planner.calls != 0 {
		t.Fatalf("expected planner not to be called, got %d", planner.calls)
	}
}

func TestLocalMigrationLedgerSnapshotPlanEndpointRejectsInvalidRequest(t *testing.T) {
	for _, tc := range []struct {
		name string
		path string
		body string
		want int
	}{
		{name: "missing target", path: "/local/db/migrations/plan-from-ledger-snapshot", body: `{"format":"go-metin2-schema-migrations-ledger-v1","entries":[]}`, want: http.StatusBadRequest},
		{name: "repeated target", path: "/local/db/migrations/plan-from-ledger-snapshot?target_version=0&target_version=1", body: `{"format":"go-metin2-schema-migrations-ledger-v1","entries":[]}`, want: http.StatusBadRequest},
		{name: "invalid target", path: "/local/db/migrations/plan-from-ledger-snapshot?target_version=abc", body: `{"format":"go-metin2-schema-migrations-ledger-v1","entries":[]}`, want: http.StatusBadRequest},
		{name: "invalid snapshot", path: "/local/db/migrations/plan-from-ledger-snapshot?target_version=0", body: `{"format":"manual","entries":[]}`, want: http.StatusBadRequest},
		{name: "oversized body", path: "/local/db/migrations/plan-from-ledger-snapshot?target_version=0", body: `{"format":"go-metin2-schema-migrations-ledger-v1","entries":[],"padding":"` + strings.Repeat("x", maxLocalMigrationLedgerSnapshotBodyBytes) + `"}`, want: http.StatusRequestEntityTooLarge},
	} {
		t.Run(tc.name, func(t *testing.T) {
			planner := &stubMigrationSnapshotPlanner{}
			mux := RegisterLocalMigrationLedgerSnapshotPlanEndpoint(NewPprofMux("gamed"), planner.PlanSnapshot)

			req := httptest.NewRequest(http.MethodPost, tc.path, strings.NewReader(tc.body))
			req.RemoteAddr = "127.0.0.1:12345"
			rec := httptest.NewRecorder()

			mux.ServeHTTP(rec, req)

			if rec.Code != tc.want {
				t.Fatalf("expected status %d, got %d", tc.want, rec.Code)
			}
			if planner.calls != 0 {
				t.Fatalf("expected planner not to be called, got %d", planner.calls)
			}
		})
	}
}

func TestLocalMigrationLedgerSnapshotPlanEndpointReportsPlannerFailure(t *testing.T) {
	planner := &stubMigrationSnapshotPlanner{err: errStubMigrationStatusInvalid}
	mux := RegisterLocalMigrationLedgerSnapshotPlanEndpoint(NewPprofMux("gamed"), planner.PlanSnapshot)

	req := httptest.NewRequest(http.MethodPost, "/local/db/migrations/plan-from-ledger-snapshot?target_version=99", strings.NewReader(`{"format":"go-metin2-schema-migrations-ledger-v1","entries":[]}`))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusConflict {
		t.Fatalf("expected status %d, got %d", http.StatusConflict, rec.Code)
	}
	if planner.calls != 1 || planner.lastTarget != 99 {
		t.Fatalf("expected planner target 99 once, calls=%d target=%d", planner.calls, planner.lastTarget)
	}
}

func TestLocalAccountCharacterRosterExportEndpointReturnsLoopbackJSON(t *testing.T) {
	exporter := &stubAccountCharacterRosterExporter{export: accountstore.AccountCharacterRosterExport{
		MigrationVersion: accountstore.AccountCharacterRosterMigrationVersion,
		MigrationName:    accountstore.AccountCharacterRosterMigrationName,
		Accounts: []accountstore.AccountCharacterRosterAccountRow{
			{ID: 101, Login: "Alpha", LoginNormalized: "alpha", Empire: 1},
		},
		Characters: []accountstore.AccountCharacterRosterCharacterRow{
			{ID: 7, AccountID: 101, Slot: 0, Name: "AlphaWar", NameNormalized: "alphawar", Level: 1, MapIndex: 1},
		},
	}}
	mux := RegisterLocalAccountCharacterRosterExportEndpoint(NewPprofMux("gamed"), exporter.Export)

	req := httptest.NewRequest(http.MethodGet, "/local/account-store/exports/account-character-roster", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, rec.Code)
	}
	if exporter.calls != 1 {
		t.Fatalf("expected exporter to be called once, got %d", exporter.calls)
	}
	if contentType := rec.Header().Get("Content-Type"); !strings.Contains(contentType, "application/json") {
		t.Fatalf("expected application/json content type, got %q", contentType)
	}
	body := rec.Body.String()
	for _, want := range []string{`"migration_version":2`, `"migration_name":"account_character_roster"`, `"login":"Alpha"`, `"login_normalized":"alpha"`, `"name":"AlphaWar"`, `"name_normalized":"alphawar"`, `"slot":0`} {
		if !strings.Contains(body, want) {
			t.Fatalf("expected roster export body to contain %s, got %s", want, body)
		}
	}
	if strings.Contains(body, "inventory") || strings.Contains(body, "equipment") || strings.Contains(body, "quickslots") {
		t.Fatalf("roster export endpoint must not expose later persistence domains, got %s", body)
	}
}

func TestLocalAccountCharacterRosterExportEndpointRejectsNonLoopbackRemoteAddr(t *testing.T) {
	exporter := &stubAccountCharacterRosterExporter{export: accountstore.AccountCharacterRosterExport{MigrationVersion: 2}}
	mux := RegisterLocalAccountCharacterRosterExportEndpoint(NewPprofMux("gamed"), exporter.Export)

	req := httptest.NewRequest(http.MethodGet, "/local/account-store/exports/account-character-roster", nil)
	req.RemoteAddr = "198.51.100.10:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected status %d, got %d", http.StatusForbidden, rec.Code)
	}
	if exporter.calls != 0 {
		t.Fatalf("expected exporter not to be called, got %d", exporter.calls)
	}
}

func TestLocalAccountCharacterRosterExportEndpointRejectsWrongMethod(t *testing.T) {
	exporter := &stubAccountCharacterRosterExporter{export: accountstore.AccountCharacterRosterExport{MigrationVersion: 2}}
	mux := RegisterLocalAccountCharacterRosterExportEndpoint(NewPprofMux("gamed"), exporter.Export)

	req := httptest.NewRequest(http.MethodPost, "/local/account-store/exports/account-character-roster", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected status %d, got %d", http.StatusMethodNotAllowed, rec.Code)
	}
	if exporter.calls != 0 {
		t.Fatalf("expected exporter not to be called, got %d", exporter.calls)
	}
}

func TestLocalAccountCharacterRosterExportEndpointReportsExporterFailure(t *testing.T) {
	exporter := &stubAccountCharacterRosterExporter{err: errStubMigrationStatusInvalid}
	mux := RegisterLocalAccountCharacterRosterExportEndpoint(NewPprofMux("gamed"), exporter.Export)

	req := httptest.NewRequest(http.MethodGet, "/local/account-store/exports/account-character-roster", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusConflict {
		t.Fatalf("expected status %d, got %d", http.StatusConflict, rec.Code)
	}
	if exporter.calls != 1 {
		t.Fatalf("expected exporter to be called once, got %d", exporter.calls)
	}
}

func TestLocalCharacterItemStateExportEndpointReturnsLoopbackJSON(t *testing.T) {
	exporter := &stubCharacterItemStateExporter{export: accountstore.CharacterItemStateExport{
		MigrationVersion: accountstore.CharacterItemStateMigrationVersion,
		MigrationName:    accountstore.CharacterItemStateMigrationName,
		InventoryItems: []accountstore.CharacterInventoryItemRow{
			{ID: 1001, CharacterID: 7, Slot: 8, Vnum: 27001, Count: 2},
		},
		EquipmentItems: []accountstore.CharacterEquipmentItemRow{
			{ID: 2001, CharacterID: 7, EquipSlot: "weapon", Vnum: 19, Count: 1},
		},
		Quickslots: []accountstore.CharacterQuickslotRow{
			{CharacterID: 7, Position: 2, Type: 1, Slot: 8},
		},
	}}
	mux := RegisterLocalCharacterItemStateExportEndpoint(NewPprofMux("gamed"), exporter.Export)

	req := httptest.NewRequest(http.MethodGet, "/local/account-store/exports/character-item-state", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, rec.Code)
	}
	if exporter.calls != 1 {
		t.Fatalf("expected exporter to be called once, got %d", exporter.calls)
	}
	if contentType := rec.Header().Get("Content-Type"); !strings.Contains(contentType, "application/json") {
		t.Fatalf("expected application/json content type, got %q", contentType)
	}
	body := rec.Body.String()
	for _, want := range []string{`"migration_version":3`, `"migration_name":"character_item_state"`, `"inventory_items":[`, `"equipment_items":[`, `"quickslots":[`, `"character_id":7`, `"equip_slot":"weapon"`, `"position":2`} {
		if !strings.Contains(body, want) {
			t.Fatalf("expected character item-state export body to contain %s, got %s", want, body)
		}
	}
	if strings.Contains(body, "accounts") || strings.Contains(body, "characters") || strings.Contains(body, "CREATE TABLE") {
		t.Fatalf("item-state export endpoint must not expose roster rows or SQL, got %s", body)
	}
}

func TestLocalCharacterItemStateExportEndpointRejectsNonLoopbackRemoteAddr(t *testing.T) {
	exporter := &stubCharacterItemStateExporter{export: accountstore.CharacterItemStateExport{MigrationVersion: 3}}
	mux := RegisterLocalCharacterItemStateExportEndpoint(NewPprofMux("gamed"), exporter.Export)

	req := httptest.NewRequest(http.MethodGet, "/local/account-store/exports/character-item-state", nil)
	req.RemoteAddr = "198.51.100.10:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected status %d, got %d", http.StatusForbidden, rec.Code)
	}
	if exporter.calls != 0 {
		t.Fatalf("expected exporter not to be called, got %d", exporter.calls)
	}
}

func TestLocalCharacterItemStateExportEndpointRejectsWrongMethod(t *testing.T) {
	exporter := &stubCharacterItemStateExporter{export: accountstore.CharacterItemStateExport{MigrationVersion: 3}}
	mux := RegisterLocalCharacterItemStateExportEndpoint(NewPprofMux("gamed"), exporter.Export)

	req := httptest.NewRequest(http.MethodPost, "/local/account-store/exports/character-item-state", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected status %d, got %d", http.StatusMethodNotAllowed, rec.Code)
	}
	if exporter.calls != 0 {
		t.Fatalf("expected exporter not to be called, got %d", exporter.calls)
	}
}

func TestLocalCharacterItemStateExportEndpointReportsExporterFailure(t *testing.T) {
	exporter := &stubCharacterItemStateExporter{err: errStubMigrationStatusInvalid}
	mux := RegisterLocalCharacterItemStateExportEndpoint(NewPprofMux("gamed"), exporter.Export)

	req := httptest.NewRequest(http.MethodGet, "/local/account-store/exports/character-item-state", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusConflict {
		t.Fatalf("expected status %d, got %d", http.StatusConflict, rec.Code)
	}
	if exporter.calls != 1 {
		t.Fatalf("expected exporter to be called once, got %d", exporter.calls)
	}
}

func TestLocalCharacterPointStateExportEndpointReturnsLoopbackJSON(t *testing.T) {
	exporter := &stubCharacterPointStateExporter{export: accountstore.CharacterPointStateExport{
		MigrationVersion: accountstore.CharacterPointStateMigrationVersion,
		MigrationName:    accountstore.CharacterPointStateMigrationName,
		Points: []accountstore.CharacterPointRow{
			{CharacterID: 7, PointIndex: 0, Value: 12},
			{CharacterID: 7, PointIndex: 1, Value: -3},
		},
	}}
	mux := RegisterLocalCharacterPointStateExportEndpoint(NewPprofMux("gamed"), exporter.Export)

	req := httptest.NewRequest(http.MethodGet, "/local/account-store/exports/character-point-state", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, rec.Code)
	}
	if exporter.calls != 1 {
		t.Fatalf("expected exporter to be called once, got %d", exporter.calls)
	}
	if contentType := rec.Header().Get("Content-Type"); !strings.Contains(contentType, "application/json") {
		t.Fatalf("expected application/json content type, got %q", contentType)
	}
	body := rec.Body.String()
	for _, want := range []string{`"migration_version":11`, `"migration_name":"character_point_state"`, `"points":[`, `"character_id":7`, `"point_index":1`, `"value":-3`} {
		if !strings.Contains(body, want) {
			t.Fatalf("expected character point-state export body to contain %s, got %s", want, body)
		}
	}
	if strings.Contains(body, "CREATE TABLE") || strings.Contains(body, "inventory_items") || strings.Contains(body, "equipment_items") {
		t.Fatalf("point-state export endpoint must not expose SQL or item-state rows, got %s", body)
	}
}

func TestLocalCharacterPointStateExportEndpointRejectsNonLoopbackRemoteAddr(t *testing.T) {
	exporter := &stubCharacterPointStateExporter{export: accountstore.CharacterPointStateExport{MigrationVersion: 11}}
	mux := RegisterLocalCharacterPointStateExportEndpoint(NewPprofMux("gamed"), exporter.Export)

	req := httptest.NewRequest(http.MethodGet, "/local/account-store/exports/character-point-state", nil)
	req.RemoteAddr = "198.51.100.10:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected status %d, got %d", http.StatusForbidden, rec.Code)
	}
	if exporter.calls != 0 {
		t.Fatalf("expected exporter not to be called, got %d", exporter.calls)
	}
}

func TestLocalCharacterPointStateExportEndpointRejectsWrongMethod(t *testing.T) {
	exporter := &stubCharacterPointStateExporter{export: accountstore.CharacterPointStateExport{MigrationVersion: 11}}
	mux := RegisterLocalCharacterPointStateExportEndpoint(NewPprofMux("gamed"), exporter.Export)

	req := httptest.NewRequest(http.MethodPost, "/local/account-store/exports/character-point-state", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected status %d, got %d", http.StatusMethodNotAllowed, rec.Code)
	}
	if exporter.calls != 0 {
		t.Fatalf("expected exporter not to be called, got %d", exporter.calls)
	}
}

func TestLocalCharacterPointStateExportEndpointReportsExporterFailure(t *testing.T) {
	exporter := &stubCharacterPointStateExporter{err: errStubMigrationStatusInvalid}
	mux := RegisterLocalCharacterPointStateExportEndpoint(NewPprofMux("gamed"), exporter.Export)

	req := httptest.NewRequest(http.MethodGet, "/local/account-store/exports/character-point-state", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusConflict {
		t.Fatalf("expected status %d, got %d", http.StatusConflict, rec.Code)
	}
	if exporter.calls != 1 {
		t.Fatalf("expected exporter to be called once, got %d", exporter.calls)
	}
}

func TestLocalCharacterItemStateQuarantineEndpointReturnsCanonicalJSON(t *testing.T) {
	body, err := json.Marshal(accountstore.CharacterItemStateExport{
		MigrationVersion: accountstore.CharacterItemStateMigrationVersion,
		MigrationName:    accountstore.CharacterItemStateMigrationName,
		InventoryItems: []accountstore.CharacterInventoryItemRow{
			{ID: 3001, CharacterID: 22, Slot: 0, Vnum: 50011, Count: 1},
			{ID: 1002, CharacterID: 11, Slot: 9, Vnum: 27002, Count: 2},
			{ID: 1001, CharacterID: 11, Slot: 5, Vnum: 27001, Count: 3, Locked: true},
		},
		EquipmentItems: []accountstore.CharacterEquipmentItemRow{
			{ID: 2001, CharacterID: 11, EquipSlot: "weapon", Vnum: 19, Count: 1},
			{ID: 2002, CharacterID: 11, EquipSlot: "body", Vnum: 12200, Count: 1, Locked: true},
		},
		Quickslots: []accountstore.CharacterQuickslotRow{
			{CharacterID: 22, Position: 1, Type: 3, Slot: 7},
			{CharacterID: 11, Position: 4, Type: 2, Slot: 9},
			{CharacterID: 11, Position: 2, Type: 1, Slot: 5},
		},
	})
	if err != nil {
		t.Fatalf("marshal quarantine body: %v", err)
	}

	mux := RegisterLocalCharacterItemStateQuarantineEndpoint(NewPprofMux("gamed"))
	req := httptest.NewRequest(http.MethodPost, "/local/account-store/exports/character-item-state/quarantine", bytes.NewReader(body))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d body=%s", http.StatusOK, rec.Code, rec.Body.String())
	}
	responseBody := rec.Body.String()
	for _, want := range []string{
		`"character_count":2`,
		`"inventory_item_count":3`,
		`"equipment_item_count":2`,
		`"quickslot_count":3`,
		`"character_ids":[11,22]`,
		`"migration_version":3`,
		`"character_id":11`,
		`"character_id":22`,
		`"equip_slot":"body"`,
	} {
		if !strings.Contains(responseBody, want) {
			t.Fatalf("expected quarantine response to contain %s, got %s", want, responseBody)
		}
	}
	if strings.Contains(responseBody, "CREATE TABLE") || strings.Contains(responseBody, "postgres://") {
		t.Fatalf("quarantine endpoint must not expose SQL or DSNs, got %s", responseBody)
	}
}

func TestLocalCharacterItemStateQuarantineEndpointRejectsNonLoopbackRemoteAddr(t *testing.T) {
	mux := RegisterLocalCharacterItemStateQuarantineEndpoint(NewPprofMux("gamed"))
	req := httptest.NewRequest(http.MethodPost, "/local/account-store/exports/character-item-state/quarantine", strings.NewReader(`{"migration_version":3,"migration_name":"character_item_state","inventory_items":[],"equipment_items":[],"quickslots":[]}`))
	req.RemoteAddr = "198.51.100.10:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected status %d, got %d", http.StatusForbidden, rec.Code)
	}
}

func TestLocalCharacterItemStateQuarantineEndpointRejectsWrongMethod(t *testing.T) {
	mux := RegisterLocalCharacterItemStateQuarantineEndpoint(NewPprofMux("gamed"))
	req := httptest.NewRequest(http.MethodGet, "/local/account-store/exports/character-item-state/quarantine", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected status %d, got %d", http.StatusMethodNotAllowed, rec.Code)
	}
}

func TestLocalCharacterItemStateQuarantineEndpointRejectsInvalidExport(t *testing.T) {
	mux := RegisterLocalCharacterItemStateQuarantineEndpoint(NewPprofMux("gamed"))
	req := httptest.NewRequest(http.MethodPost, "/local/account-store/exports/character-item-state/quarantine", strings.NewReader(`{"migration_version":11,"migration_name":"character_item_state","inventory_items":[],"equipment_items":[],"quickslots":[]}`))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusConflict {
		t.Fatalf("expected status %d, got %d", http.StatusConflict, rec.Code)
	}
}

func TestLocalCharacterItemStateQuarantineEndpointRejectsMalformedJSON(t *testing.T) {
	mux := RegisterLocalCharacterItemStateQuarantineEndpoint(NewPprofMux("gamed"))
	req := httptest.NewRequest(http.MethodPost, "/local/account-store/exports/character-item-state/quarantine", strings.NewReader(`{"migration_version":3`))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected status %d, got %d", http.StatusBadRequest, rec.Code)
	}
}

func TestNewPprofMuxDoesNotExposeLocalCharacterItemStateQuarantineByDefault(t *testing.T) {
	mux := NewPprofMux("authd")
	req := httptest.NewRequest(http.MethodPost, "/local/account-store/exports/character-item-state/quarantine", strings.NewReader(`{"migration_version":3,"migration_name":"character_item_state","inventory_items":[],"equipment_items":[],"quickslots":[]}`))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected status %d, got %d", http.StatusNotFound, rec.Code)
	}
}

func TestLocalCharacterPointStateQuarantineEndpointReturnsCanonicalJSON(t *testing.T) {
	rows := make([]accountstore.CharacterPointRow, 0, 510)
	for index := 0; index < 255; index++ {
		rows = append(rows, accountstore.CharacterPointRow{CharacterID: 22, PointIndex: uint8(index), Value: 1})
	}
	for index := 0; index < 255; index++ {
		rows = append(rows, accountstore.CharacterPointRow{CharacterID: 11, PointIndex: uint8(index), Value: 2})
	}
	body, err := json.Marshal(accountstore.CharacterPointStateExport{
		MigrationVersion: accountstore.CharacterPointStateMigrationVersion,
		MigrationName:    accountstore.CharacterPointStateMigrationName,
		Points:           rows,
	})
	if err != nil {
		t.Fatalf("marshal quarantine body: %v", err)
	}

	mux := RegisterLocalCharacterPointStateQuarantineEndpoint(NewPprofMux("gamed"))
	req := httptest.NewRequest(http.MethodPost, "/local/account-store/exports/character-point-state/quarantine", bytes.NewReader(body))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d body=%s", http.StatusOK, rec.Code, rec.Body.String())
	}
	responseBody := rec.Body.String()
	for _, want := range []string{
		`"character_count":2`,
		`"point_row_count":510`,
		`"character_ids":[11,22]`,
		`"migration_version":11`,
		`"character_id":11`,
		`"character_id":22`,
	} {
		if !strings.Contains(responseBody, want) {
			t.Fatalf("expected quarantine response to contain %s, got %s", want, responseBody)
		}
	}
	if strings.Contains(responseBody, "CREATE TABLE") || strings.Contains(responseBody, "postgres://") {
		t.Fatalf("quarantine endpoint must not expose SQL or DSNs, got %s", responseBody)
	}
}

func TestLocalCharacterPointStateQuarantineEndpointRejectsNonLoopbackRemoteAddr(t *testing.T) {
	mux := RegisterLocalCharacterPointStateQuarantineEndpoint(NewPprofMux("gamed"))
	req := httptest.NewRequest(http.MethodPost, "/local/account-store/exports/character-point-state/quarantine", strings.NewReader(`{"migration_version":11,"migration_name":"character_point_state","points":[]}`))
	req.RemoteAddr = "198.51.100.10:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected status %d, got %d", http.StatusForbidden, rec.Code)
	}
}

func TestLocalCharacterPointStateQuarantineEndpointRejectsWrongMethod(t *testing.T) {
	mux := RegisterLocalCharacterPointStateQuarantineEndpoint(NewPprofMux("gamed"))
	req := httptest.NewRequest(http.MethodGet, "/local/account-store/exports/character-point-state/quarantine", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected status %d, got %d", http.StatusMethodNotAllowed, rec.Code)
	}
}

func TestLocalCharacterPointStateQuarantineEndpointRejectsInvalidExport(t *testing.T) {
	mux := RegisterLocalCharacterPointStateQuarantineEndpoint(NewPprofMux("gamed"))
	req := httptest.NewRequest(http.MethodPost, "/local/account-store/exports/character-point-state/quarantine", strings.NewReader(`{"migration_version":3,"migration_name":"character_point_state","points":[]}`))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusConflict {
		t.Fatalf("expected status %d, got %d", http.StatusConflict, rec.Code)
	}
}

func TestLocalCharacterPointStateQuarantineEndpointRejectsMalformedJSON(t *testing.T) {
	mux := RegisterLocalCharacterPointStateQuarantineEndpoint(NewPprofMux("gamed"))
	req := httptest.NewRequest(http.MethodPost, "/local/account-store/exports/character-point-state/quarantine", strings.NewReader(`{"migration_version":11`))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected status %d, got %d", http.StatusBadRequest, rec.Code)
	}
}

func TestNewPprofMuxDoesNotExposeLocalCharacterPointStateQuarantineByDefault(t *testing.T) {
	mux := NewPprofMux("authd")
	req := httptest.NewRequest(http.MethodPost, "/local/account-store/exports/character-point-state/quarantine", strings.NewReader(`{"migration_version":11,"migration_name":"character_point_state","points":[]}`))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected status %d, got %d", http.StatusNotFound, rec.Code)
	}
}

func TestLocalCharacterMyShopUnitPricesExportEndpointReturnsLoopbackJSON(t *testing.T) {
	exporter := &stubCharacterMyShopUnitPricesExporter{export: accountstore.CharacterMyShopUnitPricesExport{
		MigrationVersion: accountstore.CharacterMyShopUnitPricesMigrationVersion,
		MigrationName:    accountstore.CharacterMyShopUnitPricesMigrationName,
		UnitPrices: []accountstore.CharacterMyShopUnitPriceRow{
			{CharacterID: 11, Vnum: 27001, UnitPrice: 500},
		},
	}}
	mux := RegisterLocalCharacterMyShopUnitPricesExportEndpoint(NewPprofMux("gamed"), exporter.Export)

	req := httptest.NewRequest(http.MethodGet, "/local/account-store/exports/character-myshop-unit-prices", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if exporter.calls != 1 {
		t.Fatalf("exporter calls = %d, want 1", exporter.calls)
	}
	body := rec.Body.String()
	for _, want := range []string{`"migration_version":23`, `"migration_name":"character_myshop_unit_prices"`, `"vnum":27001`, `"unit_price":500`} {
		if !strings.Contains(body, want) {
			t.Fatalf("response missing %s: %s", want, body)
		}
	}
}

func TestLocalCharacterMyShopUnitPricesExportEndpointRejectsNonLoopbackRemoteAddr(t *testing.T) {
	exporter := &stubCharacterMyShopUnitPricesExporter{export: accountstore.CharacterMyShopUnitPricesExport{MigrationVersion: 23}}
	mux := RegisterLocalCharacterMyShopUnitPricesExportEndpoint(NewPprofMux("gamed"), exporter.Export)
	req := httptest.NewRequest(http.MethodGet, "/local/account-store/exports/character-myshop-unit-prices", nil)
	req.RemoteAddr = "8.8.8.8:12345"
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", rec.Code)
	}
	if exporter.calls != 0 {
		t.Fatalf("exporter calls = %d, want 0", exporter.calls)
	}
}

func TestLocalCharacterMyShopUnitPricesExportEndpointRejectsWrongMethod(t *testing.T) {
	exporter := &stubCharacterMyShopUnitPricesExporter{export: accountstore.CharacterMyShopUnitPricesExport{MigrationVersion: 23}}
	mux := RegisterLocalCharacterMyShopUnitPricesExportEndpoint(NewPprofMux("gamed"), exporter.Export)
	req := httptest.NewRequest(http.MethodPost, "/local/account-store/exports/character-myshop-unit-prices", strings.NewReader("{}"))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("status = %d, want 405", rec.Code)
	}
}

func TestLocalCharacterMyShopUnitPricesQuarantineEndpointReturnsCanonicalJSON(t *testing.T) {
	body, err := json.Marshal(accountstore.CharacterMyShopUnitPricesExport{
		MigrationVersion: accountstore.CharacterMyShopUnitPricesMigrationVersion,
		MigrationName:    accountstore.CharacterMyShopUnitPricesMigrationName,
		UnitPrices: []accountstore.CharacterMyShopUnitPriceRow{
			{CharacterID: 22, Vnum: 1, UnitPrice: 0},
			{CharacterID: 11, Vnum: 27002, UnitPrice: 200},
			{CharacterID: 11, Vnum: 27001, UnitPrice: 500},
		},
	})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	mux := RegisterLocalCharacterMyShopUnitPricesQuarantineEndpoint(NewPprofMux("gamed"))
	req := httptest.NewRequest(http.MethodPost, "/local/account-store/exports/character-myshop-unit-prices/quarantine", bytes.NewReader(body))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", rec.Code, rec.Body.String())
	}
	got := rec.Body.String()
	for _, want := range []string{`"character_count":2`, `"price_row_count":3`, `"character_id":11`, `"vnum":27001`, `"unit_price":500`} {
		if !strings.Contains(got, want) {
			t.Fatalf("response missing %s: %s", want, got)
		}
	}
}

func TestLocalCharacterMyShopUnitPricesQuarantineEndpointRejectsNonLoopbackRemoteAddr(t *testing.T) {
	mux := RegisterLocalCharacterMyShopUnitPricesQuarantineEndpoint(NewPprofMux("gamed"))
	req := httptest.NewRequest(http.MethodPost, "/local/account-store/exports/character-myshop-unit-prices/quarantine", strings.NewReader("{}"))
	req.RemoteAddr = "8.8.8.8:12345"
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", rec.Code)
	}
}

func TestLocalCharacterMyShopUnitPricesQuarantineEndpointRejectsWrongMethod(t *testing.T) {
	mux := RegisterLocalCharacterMyShopUnitPricesQuarantineEndpoint(NewPprofMux("gamed"))
	req := httptest.NewRequest(http.MethodGet, "/local/account-store/exports/character-myshop-unit-prices/quarantine", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("status = %d, want 405", rec.Code)
	}
}

func TestLocalCharacterMyShopUnitPricesQuarantineEndpointRejectsInvalidExport(t *testing.T) {
	mux := RegisterLocalCharacterMyShopUnitPricesQuarantineEndpoint(NewPprofMux("gamed"))
	body := `{"migration_version":2,"migration_name":"character_myshop_unit_prices","unit_prices":[]}`
	req := httptest.NewRequest(http.MethodPost, "/local/account-store/exports/character-myshop-unit-prices/quarantine", strings.NewReader(body))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusConflict {
		t.Fatalf("status = %d, want 409", rec.Code)
	}
}

func TestNewPprofMuxDoesNotExposeLocalCharacterMyShopUnitPricesByDefault(t *testing.T) {
	mux := NewPprofMux("gamed")
	req := httptest.NewRequest(http.MethodGet, "/local/account-store/exports/character-myshop-unit-prices", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code == http.StatusOK {
		t.Fatal("default mux unexpectedly exposed myshop unit-prices export")
	}
}

func TestLocalCharacterQuestStateQuarantineEndpointReturnsCanonicalJSON(t *testing.T) {
	body, err := json.Marshal(queststate.CharacterQuestStateExport{
		MigrationVersion: queststate.CharacterQuestStateMigrationVersion,
		MigrationName:    queststate.CharacterQuestStateMigrationName,
		Flags: []queststate.CharacterQuestFlagRow{
			{CharacterID: 202, Character: "AnotherHero", QuestRef: "quest:second_arc", Flag: "zeta", Value: 3},
			{CharacterID: 101, Character: "QuestHero", QuestRef: "quest:first_steps", Flag: "step", Value: 2},
			{CharacterID: 202, Character: "AnotherHero", QuestRef: "quest:first_steps", Flag: "met_guard", Value: 1},
			{CharacterID: 101, Character: "QuestHero", QuestRef: "quest:first_steps", Flag: "met_guide", Value: 1},
		},
	})
	if err != nil {
		t.Fatalf("marshal quarantine body: %v", err)
	}

	mux := RegisterLocalCharacterQuestStateQuarantineEndpoint(NewPprofMux("gamed"))
	req := httptest.NewRequest(http.MethodPost, "/local/quest-state/exports/character-quest-state/quarantine", bytes.NewReader(body))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d body=%s", http.StatusOK, rec.Code, rec.Body.String())
	}
	responseBody := rec.Body.String()
	for _, want := range []string{
		`"character_count":2`,
		`"flag_count":4`,
		`"character_ids":[101,202]`,
		`"migration_version":4`,
		`"character_id":101`,
		`"character_id":202`,
		`"flag":"met_guide"`,
		`"flag":"step"`,
	} {
		if !strings.Contains(responseBody, want) {
			t.Fatalf("expected quarantine response to contain %s, got %s", want, responseBody)
		}
	}
	if strings.Contains(responseBody, "CREATE TABLE") || strings.Contains(responseBody, "postgres://") {
		t.Fatalf("quarantine endpoint must not expose SQL or DSNs, got %s", responseBody)
	}
}

func TestLocalCharacterQuestStateQuarantineEndpointRejectsNonLoopbackRemoteAddr(t *testing.T) {
	mux := RegisterLocalCharacterQuestStateQuarantineEndpoint(NewPprofMux("gamed"))
	req := httptest.NewRequest(http.MethodPost, "/local/quest-state/exports/character-quest-state/quarantine", strings.NewReader(`{"migration_version":4,"migration_name":"character_quest_state","flags":[]}`))
	req.RemoteAddr = "198.51.100.10:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected status %d, got %d", http.StatusForbidden, rec.Code)
	}
}

func TestLocalCharacterQuestStateQuarantineEndpointRejectsWrongMethod(t *testing.T) {
	mux := RegisterLocalCharacterQuestStateQuarantineEndpoint(NewPprofMux("gamed"))
	req := httptest.NewRequest(http.MethodGet, "/local/quest-state/exports/character-quest-state/quarantine", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected status %d, got %d", http.StatusMethodNotAllowed, rec.Code)
	}
}

func TestLocalCharacterQuestStateQuarantineEndpointRejectsInvalidExport(t *testing.T) {
	mux := RegisterLocalCharacterQuestStateQuarantineEndpoint(NewPprofMux("gamed"))
	req := httptest.NewRequest(http.MethodPost, "/local/quest-state/exports/character-quest-state/quarantine", strings.NewReader(`{"migration_version":3,"migration_name":"character_quest_state","flags":[]}`))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusConflict {
		t.Fatalf("expected status %d, got %d", http.StatusConflict, rec.Code)
	}
}

func TestLocalCharacterQuestStateQuarantineEndpointRejectsMalformedJSON(t *testing.T) {
	mux := RegisterLocalCharacterQuestStateQuarantineEndpoint(NewPprofMux("gamed"))
	req := httptest.NewRequest(http.MethodPost, "/local/quest-state/exports/character-quest-state/quarantine", strings.NewReader(`{"migration_version":4`))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected status %d, got %d", http.StatusBadRequest, rec.Code)
	}
}

func TestNewPprofMuxDoesNotExposeLocalCharacterQuestStateQuarantineByDefault(t *testing.T) {
	mux := NewPprofMux("authd")
	req := httptest.NewRequest(http.MethodPost, "/local/quest-state/exports/character-quest-state/quarantine", strings.NewReader(`{"migration_version":4,"migration_name":"character_quest_state","flags":[]}`))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected status %d, got %d", http.StatusNotFound, rec.Code)
	}
}

func TestLocalStaticActorContentStateQuarantineEndpointReturnsCanonicalJSON(t *testing.T) {
	mapIndex := uint32(42)
	x := int32(1700)
	y := int32(2800)
	body, err := json.Marshal(staticstore.StaticActorContentStateExport{
		MigrationVersion: staticstore.StaticActorContentStateMigrationVersion,
		MigrationName:    staticstore.StaticActorContentStateMigrationName,
		InteractionDefinitions: []staticstore.InteractionDefinitionRow{
			{Kind: interactionstore.KindTalk, Ref: "npc:village_guard", Text: "VillageGuard : Keep your blade sharp."},
			{Kind: interactionstore.KindInfo, Ref: "lore:alchemist", Text: "The alchemist studies forgotten herbs."},
			{Kind: interactionstore.KindWarp, Ref: "npc:teleporter", Text: "Step through the gate.", MapIndex: &mapIndex, X: &x, Y: &y},
			{Kind: interactionstore.KindShopPreview, Ref: "npc:merchant", Title: "Village Merchant"},
		},
		MerchantCatalogEntries: []staticstore.InteractionMerchantCatalogEntryRow{
			{DefinitionKind: interactionstore.KindShopPreview, DefinitionRef: "npc:merchant", Slot: 1, ItemVnum: 11200, Price: 500, Count: 1},
			{DefinitionKind: interactionstore.KindShopPreview, DefinitionRef: "npc:merchant", Slot: 0, ItemVnum: 27001, Price: 50, Count: 2},
		},
		QuestFlagRewardItems:  []staticstore.InteractionQuestFlagItemRow{},
		QuestFlagConsumeItems: []staticstore.InteractionQuestFlagItemRow{},
		StaticActors: []staticstore.StaticActorContentStateRow{
			{EntityID: 2, Name: "VillageMerchant", MapIndex: 1, X: 469500, Y: 964300, RaceNum: 20001, InteractionKind: interactionstore.KindShopPreview, InteractionRef: "npc:merchant"},
			{EntityID: 9, Name: "VillageGuard", MapIndex: 1, X: 469300, Y: 964200, RaceNum: 20355, InteractionKind: interactionstore.KindTalk, InteractionRef: "npc:village_guard"},
			{EntityID: 7, Name: "PracticeMob", MapIndex: 42, X: 1800, Y: 2900, RaceNum: 101, SpawnHomeMapIndex: &mapIndex, SpawnHomeX: &x, SpawnHomeY: &y, CombatProfile: "practice_mob", SpawnGroupRef: "practice.reward_mob", RewardExperience: 25, RewardGold: 12},
		},
		RewardDrops: []staticstore.StaticActorRewardDropRow{
			{EntityID: 7, Position: 1, ItemVnum: 27002},
			{EntityID: 7, Position: 0, ItemVnum: 27001},
		},
		CombatProfiles:                []staticstore.StaticActorCombatProfileRow{},
		CombatProfileDeathRewardDrops: []staticstore.StaticActorCombatProfileDropRow{},
	})
	if err != nil {
		t.Fatalf("marshal quarantine body: %v", err)
	}

	mux := RegisterLocalStaticActorContentStateQuarantineEndpoint(NewPprofMux("gamed"))
	req := httptest.NewRequest(http.MethodPost, "/local/static-actors/exports/static-actor-content-state/quarantine", bytes.NewReader(body))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d body=%s", http.StatusOK, rec.Code, rec.Body.String())
	}
	responseBody := rec.Body.String()
	for _, want := range []string{
		`"interaction_definition_count":4`,
		`"merchant_catalog_entry_count":2`,
		`"quest_flag_reward_item_count":0`,
		`"quest_flag_consume_item_count":0`,
		`"static_actor_count":3`,
		`"reward_drop_count":2`,
		`"combat_profile_count":0`,
		`"entity_ids":[2,7,9]`,
		`"migration_version":13`,
		`"kind":"info"`,
		`"kind":"shop_preview"`,
		`"kind":"talk"`,
		`"kind":"warp"`,
		`"ref":"npc:village_guard"`,
	} {
		if !strings.Contains(responseBody, want) {
			t.Fatalf("expected quarantine response to contain %s, got %s", want, responseBody)
		}
	}
	if strings.Contains(responseBody, "CREATE TABLE") || strings.Contains(responseBody, "postgres://") {
		t.Fatalf("quarantine endpoint must not expose SQL or DSNs, got %s", responseBody)
	}
}

func TestLocalStaticActorContentStateQuarantineEndpointRejectsNonLoopbackRemoteAddr(t *testing.T) {
	mux := RegisterLocalStaticActorContentStateQuarantineEndpoint(NewPprofMux("gamed"))
	req := httptest.NewRequest(http.MethodPost, "/local/static-actors/exports/static-actor-content-state/quarantine", strings.NewReader(`{"migration_version":13,"migration_name":"static_actor_combat_profile_state","interaction_definitions":[],"merchant_catalog_entries":[],"quest_flag_reward_items":[],"quest_flag_consume_items":[],"static_actors":[],"reward_drops":[],"combat_profiles":[],"combat_profile_death_reward_drops":[]}`))
	req.RemoteAddr = "198.51.100.10:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected status %d, got %d", http.StatusForbidden, rec.Code)
	}
}

func TestLocalStaticActorContentStateQuarantineEndpointRejectsWrongMethod(t *testing.T) {
	mux := RegisterLocalStaticActorContentStateQuarantineEndpoint(NewPprofMux("gamed"))
	req := httptest.NewRequest(http.MethodGet, "/local/static-actors/exports/static-actor-content-state/quarantine", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected status %d, got %d", http.StatusMethodNotAllowed, rec.Code)
	}
}

func TestLocalStaticActorContentStateQuarantineEndpointRejectsInvalidExport(t *testing.T) {
	mux := RegisterLocalStaticActorContentStateQuarantineEndpoint(NewPprofMux("gamed"))
	req := httptest.NewRequest(http.MethodPost, "/local/static-actors/exports/static-actor-content-state/quarantine", strings.NewReader(`{"migration_version":4,"migration_name":"static_actor_content_state","interaction_definitions":[],"merchant_catalog_entries":[],"quest_flag_reward_items":[],"quest_flag_consume_items":[],"static_actors":[],"reward_drops":[],"combat_profiles":[],"combat_profile_death_reward_drops":[]}`))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusConflict {
		t.Fatalf("expected status %d, got %d", http.StatusConflict, rec.Code)
	}
}

func TestLocalStaticActorContentStateQuarantineEndpointRejectsMalformedJSON(t *testing.T) {
	mux := RegisterLocalStaticActorContentStateQuarantineEndpoint(NewPprofMux("gamed"))
	req := httptest.NewRequest(http.MethodPost, "/local/static-actors/exports/static-actor-content-state/quarantine", strings.NewReader(`{"migration_version":13`))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected status %d, got %d", http.StatusBadRequest, rec.Code)
	}
}

func TestNewPprofMuxDoesNotExposeLocalStaticActorContentStateQuarantineByDefault(t *testing.T) {
	mux := NewPprofMux("authd")
	req := httptest.NewRequest(http.MethodPost, "/local/static-actors/exports/static-actor-content-state/quarantine", strings.NewReader(`{"migration_version":13,"migration_name":"static_actor_combat_profile_state","interaction_definitions":[],"merchant_catalog_entries":[],"quest_flag_reward_items":[],"quest_flag_consume_items":[],"static_actors":[],"reward_drops":[],"combat_profiles":[],"combat_profile_death_reward_drops":[]}`))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected status %d, got %d", http.StatusNotFound, rec.Code)
	}
}

func TestLocalAuthLoginTicketHandoffQuarantineEndpointReturnsCanonicalJSON(t *testing.T) {
	issuedAlpha := time.Date(2026, 8, 19, 9, 30, 0, 0, time.UTC)
	issuedZeta := time.Date(2026, 8, 19, 10, 45, 0, 0, time.UTC)
	body, err := json.Marshal(loginticket.AuthLoginTicketHandoffExport{
		MigrationVersion: loginticket.AuthLoginTicketHandoffMigrationVersion,
		MigrationName:    loginticket.AuthLoginTicketHandoffMigrationName,
		Tickets: []loginticket.AuthLoginTicketHandoffRow{
			{
				LoginKey:               0x02000000,
				IssuedAt:               issuedZeta,
				Login:                  "zeta",
				LoginNormalized:        "zeta",
				Empire:                 3,
				CharactersSnapshotJSON: `[]`,
			},
			{
				LoginKey:               0x01020304,
				IssuedAt:               issuedAlpha,
				Login:                  "Alpha",
				LoginNormalized:        "alpha",
				Empire:                 1,
				CharactersSnapshotJSON: `[{"id":7,"name":"AlphaWar","level":1,"map_index":1,"inventory":[],"equipment":[],"quickslots":[]}]`,
			},
		},
	})
	if err != nil {
		t.Fatalf("marshal quarantine body: %v", err)
	}

	mux := RegisterLocalAuthLoginTicketHandoffQuarantineEndpoint(NewPprofMux("gamed"))
	req := httptest.NewRequest(http.MethodPost, "/local/login-tickets/exports/auth-login-ticket-handoff/quarantine", bytes.NewReader(body))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d body=%s", http.StatusOK, rec.Code, rec.Body.String())
	}
	responseBody := rec.Body.String()
	for _, want := range []string{
		`"ticket_count":2`,
		`"active_ticket_count":2`,
		`"login_keys":[16909060,33554432]`,
		`"migration_version":7`,
		`"login":"Alpha"`,
		`"login":"zeta"`,
		`"login_normalized":"alpha"`,
	} {
		if !strings.Contains(responseBody, want) {
			t.Fatalf("expected quarantine response to contain %s, got %s", want, responseBody)
		}
	}
	if strings.Contains(responseBody, "CREATE TABLE") || strings.Contains(responseBody, "postgres://") {
		t.Fatalf("quarantine endpoint must not expose SQL or DSNs, got %s", responseBody)
	}
}

func TestLocalAuthLoginTicketHandoffQuarantineEndpointRejectsNonLoopbackRemoteAddr(t *testing.T) {
	mux := RegisterLocalAuthLoginTicketHandoffQuarantineEndpoint(NewPprofMux("gamed"))
	req := httptest.NewRequest(http.MethodPost, "/local/login-tickets/exports/auth-login-ticket-handoff/quarantine", strings.NewReader(`{"migration_version":7,"migration_name":"auth_login_ticket_handoff","tickets":[]}`))
	req.RemoteAddr = "198.51.100.10:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected status %d, got %d", http.StatusForbidden, rec.Code)
	}
}

func TestLocalAuthLoginTicketHandoffQuarantineEndpointRejectsWrongMethod(t *testing.T) {
	mux := RegisterLocalAuthLoginTicketHandoffQuarantineEndpoint(NewPprofMux("gamed"))
	req := httptest.NewRequest(http.MethodGet, "/local/login-tickets/exports/auth-login-ticket-handoff/quarantine", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected status %d, got %d", http.StatusMethodNotAllowed, rec.Code)
	}
}

func TestLocalAuthLoginTicketHandoffQuarantineEndpointRejectsInvalidExport(t *testing.T) {
	mux := RegisterLocalAuthLoginTicketHandoffQuarantineEndpoint(NewPprofMux("gamed"))
	req := httptest.NewRequest(http.MethodPost, "/local/login-tickets/exports/auth-login-ticket-handoff/quarantine", strings.NewReader(`{"migration_version":4,"migration_name":"auth_login_ticket_handoff","tickets":[]}`))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusConflict {
		t.Fatalf("expected status %d, got %d", http.StatusConflict, rec.Code)
	}
}

func TestLocalAuthLoginTicketHandoffQuarantineEndpointRejectsMalformedJSON(t *testing.T) {
	mux := RegisterLocalAuthLoginTicketHandoffQuarantineEndpoint(NewPprofMux("gamed"))
	req := httptest.NewRequest(http.MethodPost, "/local/login-tickets/exports/auth-login-ticket-handoff/quarantine", strings.NewReader(`{"migration_version":7`))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected status %d, got %d", http.StatusBadRequest, rec.Code)
	}
}

func TestNewPprofMuxDoesNotExposeLocalAuthLoginTicketHandoffQuarantineByDefault(t *testing.T) {
	mux := NewPprofMux("authd")
	req := httptest.NewRequest(http.MethodPost, "/local/login-tickets/exports/auth-login-ticket-handoff/quarantine", strings.NewReader(`{"migration_version":7,"migration_name":"auth_login_ticket_handoff","tickets":[]}`))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected status %d, got %d", http.StatusNotFound, rec.Code)
	}
}

func TestLocalAccountCharacterRosterQuarantineEndpointReturnsCanonicalJSON(t *testing.T) {
	body, err := json.Marshal(accountstore.AccountCharacterRosterExport{
		MigrationVersion: accountstore.AccountCharacterRosterMigrationVersion,
		MigrationName:    accountstore.AccountCharacterRosterMigrationName,
		Accounts: []accountstore.AccountCharacterRosterAccountRow{
			{ID: 200, Login: "Bravo", LoginNormalized: "bravo", Empire: 2},
			{ID: 100, Login: "Alpha", LoginNormalized: "alpha", Empire: 1},
		},
		Characters: []accountstore.AccountCharacterRosterCharacterRow{
			{ID: 22, AccountID: 200, Slot: 1, Name: "BravoNinja", NameNormalized: "bravoninja", Level: 7, MapIndex: 42, Gold: 500},
			{ID: 12, AccountID: 100, Slot: 3, Name: "AlphaSura", NameNormalized: "alphasura", Level: 4, MapIndex: 1},
			{ID: 11, AccountID: 100, Slot: 0, Name: "AlphaWar", NameNormalized: "alphawar", Level: 5, MapIndex: 1, Gold: 1234},
		},
	})
	if err != nil {
		t.Fatalf("marshal quarantine body: %v", err)
	}

	mux := RegisterLocalAccountCharacterRosterQuarantineEndpoint(NewPprofMux("gamed"))
	req := httptest.NewRequest(http.MethodPost, "/local/account-store/exports/account-character-roster/quarantine", bytes.NewReader(body))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d body=%s", http.StatusOK, rec.Code, rec.Body.String())
	}
	responseBody := rec.Body.String()
	for _, want := range []string{
		`"account_count":2`,
		`"character_count":3`,
		`"account_ids":[100,200]`,
		`"character_ids":[11,12,22]`,
		`"migration_version":2`,
		`"login":"Alpha"`,
		`"login":"Bravo"`,
		`"name":"AlphaWar"`,
		`"name":"BravoNinja"`,
	} {
		if !strings.Contains(responseBody, want) {
			t.Fatalf("expected quarantine response to contain %s, got %s", want, responseBody)
		}
	}
	if strings.Contains(responseBody, "CREATE TABLE") || strings.Contains(responseBody, "postgres://") {
		t.Fatalf("quarantine endpoint must not expose SQL or DSNs, got %s", responseBody)
	}
}

func TestLocalAccountCharacterRosterQuarantineEndpointRejectsNonLoopbackRemoteAddr(t *testing.T) {
	mux := RegisterLocalAccountCharacterRosterQuarantineEndpoint(NewPprofMux("gamed"))
	req := httptest.NewRequest(http.MethodPost, "/local/account-store/exports/account-character-roster/quarantine", strings.NewReader(`{"migration_version":2,"migration_name":"account_character_roster","accounts":[],"characters":[]}`))
	req.RemoteAddr = "198.51.100.10:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected status %d, got %d", http.StatusForbidden, rec.Code)
	}
}

func TestLocalAccountCharacterRosterQuarantineEndpointRejectsWrongMethod(t *testing.T) {
	mux := RegisterLocalAccountCharacterRosterQuarantineEndpoint(NewPprofMux("gamed"))
	req := httptest.NewRequest(http.MethodGet, "/local/account-store/exports/account-character-roster/quarantine", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected status %d, got %d", http.StatusMethodNotAllowed, rec.Code)
	}
}

func TestLocalAccountCharacterRosterQuarantineEndpointRejectsInvalidExport(t *testing.T) {
	mux := RegisterLocalAccountCharacterRosterQuarantineEndpoint(NewPprofMux("gamed"))
	req := httptest.NewRequest(http.MethodPost, "/local/account-store/exports/account-character-roster/quarantine", strings.NewReader(`{"migration_version":3,"migration_name":"account_character_roster","accounts":[],"characters":[]}`))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusConflict {
		t.Fatalf("expected status %d, got %d", http.StatusConflict, rec.Code)
	}
}

func TestLocalAccountCharacterRosterQuarantineEndpointRejectsMalformedJSON(t *testing.T) {
	mux := RegisterLocalAccountCharacterRosterQuarantineEndpoint(NewPprofMux("gamed"))
	req := httptest.NewRequest(http.MethodPost, "/local/account-store/exports/account-character-roster/quarantine", strings.NewReader(`{"migration_version":2`))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected status %d, got %d", http.StatusBadRequest, rec.Code)
	}
}

func TestNewPprofMuxDoesNotExposeLocalAccountCharacterRosterQuarantineByDefault(t *testing.T) {
	mux := NewPprofMux("authd")
	req := httptest.NewRequest(http.MethodPost, "/local/account-store/exports/account-character-roster/quarantine", strings.NewReader(`{"migration_version":2,"migration_name":"account_character_roster","accounts":[],"characters":[]}`))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected status %d, got %d", http.StatusNotFound, rec.Code)
	}
}

func TestLocalAuthLoginTicketHandoffExportEndpointReturnsLoopbackJSON(t *testing.T) {
	issuedAt := time.Date(2026, 8, 12, 9, 30, 0, 0, time.UTC)
	exporter := &stubAuthLoginTicketHandoffExporter{export: loginticket.AuthLoginTicketHandoffExport{
		MigrationVersion: loginticket.AuthLoginTicketHandoffMigrationVersion,
		MigrationName:    loginticket.AuthLoginTicketHandoffMigrationName,
		Tickets: []loginticket.AuthLoginTicketHandoffRow{
			{LoginKey: 0x01020304, IssuedAt: issuedAt, Login: "Alpha", LoginNormalized: "alpha", Empire: 1, CharactersSnapshotJSON: `[{"id":7,"name":"AlphaWar"}]`},
		},
	}}
	mux := RegisterLocalAuthLoginTicketHandoffExportEndpoint(NewPprofMux("gamed"), exporter.Export)

	req := httptest.NewRequest(http.MethodGet, "/local/login-tickets/exports/auth-login-ticket-handoff", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, rec.Code)
	}
	if exporter.calls != 1 {
		t.Fatalf("expected exporter to be called once, got %d", exporter.calls)
	}
	if contentType := rec.Header().Get("Content-Type"); !strings.Contains(contentType, "application/json") {
		t.Fatalf("expected application/json content type, got %q", contentType)
	}
	body := rec.Body.String()
	for _, want := range []string{`"migration_version":7`, `"migration_name":"auth_login_ticket_handoff"`, `"tickets":[`, `"login_key":16909060`, `"login":"Alpha"`, `"login_normalized":"alpha"`, `"empire":1`, `"characters_snapshot_json":"[{\"id\":7,\"name\":\"AlphaWar\"}]"`} {
		if !strings.Contains(body, want) {
			t.Fatalf("expected auth login-ticket handoff export body to contain %s, got %s", want, body)
		}
	}
	if strings.Contains(body, "CREATE TABLE") || strings.Contains(body, `"password"`) {
		t.Fatalf("auth login-ticket handoff export endpoint must not expose SQL or secrets, got %s", body)
	}
}

func TestLocalAuthLoginTicketHandoffExportEndpointRejectsNonLoopbackRemoteAddr(t *testing.T) {
	exporter := &stubAuthLoginTicketHandoffExporter{export: loginticket.AuthLoginTicketHandoffExport{MigrationVersion: 7}}
	mux := RegisterLocalAuthLoginTicketHandoffExportEndpoint(NewPprofMux("gamed"), exporter.Export)

	req := httptest.NewRequest(http.MethodGet, "/local/login-tickets/exports/auth-login-ticket-handoff", nil)
	req.RemoteAddr = "198.51.100.10:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected status %d, got %d", http.StatusForbidden, rec.Code)
	}
	if exporter.calls != 0 {
		t.Fatalf("expected exporter not to be called, got %d", exporter.calls)
	}
}

func TestLocalAuthLoginTicketHandoffExportEndpointRejectsWrongMethod(t *testing.T) {
	exporter := &stubAuthLoginTicketHandoffExporter{export: loginticket.AuthLoginTicketHandoffExport{MigrationVersion: 7}}
	mux := RegisterLocalAuthLoginTicketHandoffExportEndpoint(NewPprofMux("gamed"), exporter.Export)

	req := httptest.NewRequest(http.MethodPost, "/local/login-tickets/exports/auth-login-ticket-handoff", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected status %d, got %d", http.StatusMethodNotAllowed, rec.Code)
	}
	if exporter.calls != 0 {
		t.Fatalf("expected exporter not to be called, got %d", exporter.calls)
	}
}

func TestLocalAuthLoginTicketHandoffExportEndpointReportsExporterFailure(t *testing.T) {
	exporter := &stubAuthLoginTicketHandoffExporter{err: errStubMigrationStatusInvalid}
	mux := RegisterLocalAuthLoginTicketHandoffExportEndpoint(NewPprofMux("gamed"), exporter.Export)

	req := httptest.NewRequest(http.MethodGet, "/local/login-tickets/exports/auth-login-ticket-handoff", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusConflict {
		t.Fatalf("expected status %d, got %d", http.StatusConflict, rec.Code)
	}
	if exporter.calls != 1 {
		t.Fatalf("expected exporter to be called once, got %d", exporter.calls)
	}
}

func TestLocalItemTemplateStateExportEndpointReturnsLoopbackJSON(t *testing.T) {
	exporter := &stubItemTemplateStateExporter{export: itemstore.ItemTemplateStateExport{
		MigrationVersion: itemstore.ItemTemplateStateMigrationVersion,
		MigrationName:    itemstore.ItemTemplateStateMigrationName,
		Templates: []itemstore.ItemTemplateRow{
			{Vnum: 27001, Name: "Small Red Potion", Stackable: true, MaxCount: 200, ShopBuyPrice: 50},
		},
		Sockets: []itemstore.ItemTemplateSocketRow{
			{Vnum: 27001, Position: 0, Value: 1},
		},
		Attributes: []itemstore.ItemTemplateAttributeRow{
			{Vnum: 27001, Position: 0, Type: 1, Value: 10},
		},
		UseEffects: []itemstore.ItemTemplateUseEffectRow{
			{Vnum: 27001, PointType: 7, PointIndex: 1, PointDelta: 25, ConsumeCount: 1, Message: "Recovered HP"},
		},
	}}
	mux := RegisterLocalItemTemplateStateExportEndpoint(NewPprofMux("gamed"), exporter.Export)

	req := httptest.NewRequest(http.MethodGet, "/local/item-templates/exports/item-template-state", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, rec.Code)
	}
	if exporter.calls != 1 {
		t.Fatalf("expected exporter to be called once, got %d", exporter.calls)
	}
	if contentType := rec.Header().Get("Content-Type"); !strings.Contains(contentType, "application/json") {
		t.Fatalf("expected application/json content type, got %q", contentType)
	}
	body := rec.Body.String()
	for _, want := range []string{`"migration_version":9`, `"migration_name":"item_template_refine_info"`, `"templates":[`, `"sockets":[`, `"attributes":[`, `"use_effects":[`, `"refine_infos":`, `"refine_materials":`, `"vnum":27001`, `"shop_buy_price":50`, `"point_delta":25`} {
		if !strings.Contains(body, want) {
			t.Fatalf("expected item-template-state export body to contain %s, got %s", want, body)
		}
	}
	if strings.Contains(body, "CREATE TABLE") {
		t.Fatalf("item-template-state export endpoint must not expose SQL, got %s", body)
	}
}

func TestLocalItemTemplateStateExportEndpointRejectsNonLoopbackRemoteAddr(t *testing.T) {
	exporter := &stubItemTemplateStateExporter{export: itemstore.ItemTemplateStateExport{MigrationVersion: 5}}
	mux := RegisterLocalItemTemplateStateExportEndpoint(NewPprofMux("gamed"), exporter.Export)

	req := httptest.NewRequest(http.MethodGet, "/local/item-templates/exports/item-template-state", nil)
	req.RemoteAddr = "198.51.100.10:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected status %d, got %d", http.StatusForbidden, rec.Code)
	}
	if exporter.calls != 0 {
		t.Fatalf("expected exporter not to be called, got %d", exporter.calls)
	}
}

func TestLocalItemTemplateStateExportEndpointRejectsWrongMethod(t *testing.T) {
	exporter := &stubItemTemplateStateExporter{export: itemstore.ItemTemplateStateExport{MigrationVersion: 5}}
	mux := RegisterLocalItemTemplateStateExportEndpoint(NewPprofMux("gamed"), exporter.Export)

	req := httptest.NewRequest(http.MethodPost, "/local/item-templates/exports/item-template-state", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected status %d, got %d", http.StatusMethodNotAllowed, rec.Code)
	}
	if exporter.calls != 0 {
		t.Fatalf("expected exporter not to be called, got %d", exporter.calls)
	}
}

func TestLocalItemTemplateStateExportEndpointReportsExporterFailure(t *testing.T) {
	exporter := &stubItemTemplateStateExporter{err: errStubMigrationStatusInvalid}
	mux := RegisterLocalItemTemplateStateExportEndpoint(NewPprofMux("gamed"), exporter.Export)

	req := httptest.NewRequest(http.MethodGet, "/local/item-templates/exports/item-template-state", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusConflict {
		t.Fatalf("expected status %d, got %d", http.StatusConflict, rec.Code)
	}
	if exporter.calls != 1 {
		t.Fatalf("expected exporter to be called once, got %d", exporter.calls)
	}
}

func TestLocalItemTemplateStateQuarantineEndpointReturnsCanonicalJSON(t *testing.T) {
	body, err := json.Marshal(itemstore.ItemTemplateStateExport{
		MigrationVersion: itemstore.ItemTemplateStateMigrationVersion,
		MigrationName:    itemstore.ItemTemplateStateMigrationName,
		Templates: []itemstore.ItemTemplateRow{
			{Vnum: 27001, Name: "Small Red Potion", Stackable: true, MaxCount: 200, AntiSafebox: true, SafeboxRejectText: "blocked"},
			{Vnum: 11200, Name: "Wooden Sword", Stackable: false, MaxCount: 1, Refineable: true, EquipSlot: "weapon"},
		},
		Sockets: []itemstore.ItemTemplateSocketRow{
			{Vnum: 27001, Position: 2, Value: 3},
			{Vnum: 27001, Position: 0, Value: 1},
		},
		Attributes: []itemstore.ItemTemplateAttributeRow{
			{Vnum: 27001, Position: 0, Type: 1, Value: 10},
		},
		UseEffects: []itemstore.ItemTemplateUseEffectRow{
			{Vnum: 27001, PointType: 7, PointIndex: 1, PointDelta: 25, ConsumeCount: 1, Message: "Recovered HP"},
		},
		EquipEffects: []itemstore.ItemTemplateEquipEffectRow{
			{Vnum: 11200, PointType: 1, PointIndex: 0, PointDelta: 4},
		},
		RefineInfos: []itemstore.ItemTemplateRefineInfoRow{
			{Vnum: 11200, ResultVnum: 11201, Cost: 2500, Probability: 75},
		},
		RefineMaterials: []itemstore.ItemTemplateRefineMaterialRow{
			{Vnum: 11200, Position: 1, ItemVnum: 27002, Count: 3},
			{Vnum: 11200, Position: 0, ItemVnum: 27001, Count: 2},
		},
	})
	if err != nil {
		t.Fatalf("marshal quarantine body: %v", err)
	}

	mux := RegisterLocalItemTemplateStateQuarantineEndpoint(NewPprofMux("gamed"))
	req := httptest.NewRequest(http.MethodPost, "/local/item-templates/exports/item-template-state/quarantine", bytes.NewReader(body))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d body=%s", http.StatusOK, rec.Code, rec.Body.String())
	}
	responseBody := rec.Body.String()
	for _, want := range []string{
		`"template_count":2`,
		`"socket_count":2`,
		`"attribute_count":1`,
		`"use_effect_count":1`,
		`"equip_effect_count":1`,
		`"refine_info_count":1`,
		`"refine_material_count":2`,
		`"vnums":[11200,27001]`,
		`"migration_version":9`,
		`"vnum":11200`,
		`"vnum":27001`,
	} {
		if !strings.Contains(responseBody, want) {
			t.Fatalf("expected quarantine response to contain %s, got %s", want, responseBody)
		}
	}
	if strings.Contains(responseBody, "CREATE TABLE") || strings.Contains(responseBody, "postgres://") {
		t.Fatalf("quarantine endpoint must not expose SQL or DSNs, got %s", responseBody)
	}
}

func TestLocalItemTemplateStateQuarantineEndpointRejectsNonLoopbackRemoteAddr(t *testing.T) {
	mux := RegisterLocalItemTemplateStateQuarantineEndpoint(NewPprofMux("gamed"))
	req := httptest.NewRequest(http.MethodPost, "/local/item-templates/exports/item-template-state/quarantine", strings.NewReader(`{"migration_version":9,"migration_name":"item_template_refine_info","templates":[],"sockets":[],"attributes":[],"use_effects":[],"equip_effects":[],"refine_infos":[],"refine_materials":[]}`))
	req.RemoteAddr = "198.51.100.10:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected status %d, got %d", http.StatusForbidden, rec.Code)
	}
}

func TestLocalItemTemplateStateQuarantineEndpointRejectsWrongMethod(t *testing.T) {
	mux := RegisterLocalItemTemplateStateQuarantineEndpoint(NewPprofMux("gamed"))
	req := httptest.NewRequest(http.MethodGet, "/local/item-templates/exports/item-template-state/quarantine", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected status %d, got %d", http.StatusMethodNotAllowed, rec.Code)
	}
}

func TestLocalItemTemplateStateQuarantineEndpointRejectsInvalidExport(t *testing.T) {
	mux := RegisterLocalItemTemplateStateQuarantineEndpoint(NewPprofMux("gamed"))
	req := httptest.NewRequest(http.MethodPost, "/local/item-templates/exports/item-template-state/quarantine", strings.NewReader(`{"migration_version":5,"migration_name":"item_template_refine_info","templates":[],"sockets":[],"attributes":[],"use_effects":[],"equip_effects":[],"refine_infos":[],"refine_materials":[]}`))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusConflict {
		t.Fatalf("expected status %d, got %d", http.StatusConflict, rec.Code)
	}
}

func TestLocalItemTemplateStateQuarantineEndpointRejectsMalformedJSON(t *testing.T) {
	mux := RegisterLocalItemTemplateStateQuarantineEndpoint(NewPprofMux("gamed"))
	req := httptest.NewRequest(http.MethodPost, "/local/item-templates/exports/item-template-state/quarantine", strings.NewReader(`{"migration_version":9`))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected status %d, got %d", http.StatusBadRequest, rec.Code)
	}
}

func TestNewPprofMuxDoesNotExposeLocalItemTemplateStateQuarantineByDefault(t *testing.T) {
	mux := NewPprofMux("authd")
	req := httptest.NewRequest(http.MethodPost, "/local/item-templates/exports/item-template-state/quarantine", strings.NewReader(`{"migration_version":9,"migration_name":"item_template_refine_info","templates":[],"sockets":[],"attributes":[],"use_effects":[],"equip_effects":[],"refine_infos":[],"refine_materials":[]}`))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected status %d, got %d", http.StatusNotFound, rec.Code)
	}
}

func TestLocalStaticActorContentStateExportEndpointReturnsLoopbackJSON(t *testing.T) {
	exporter := &stubStaticActorContentStateExporter{export: staticstore.StaticActorContentStateExport{
		MigrationVersion: staticstore.StaticActorContentStateMigrationVersion,
		MigrationName:    staticstore.StaticActorContentStateMigrationName,
		InteractionDefinitions: []staticstore.InteractionDefinitionRow{
			{Kind: "talk", Ref: "npc:village_guard", Text: "VillageGuard : Keep your blade sharp."},
		},
		MerchantCatalogEntries: []staticstore.InteractionMerchantCatalogEntryRow{
			{DefinitionKind: "shop_preview", DefinitionRef: "npc:merchant", Slot: 0, ItemVnum: 27001, Price: 50, Count: 1},
		},
		QuestFlagRewardItems:  []staticstore.InteractionQuestFlagItemRow{},
		QuestFlagConsumeItems: []staticstore.InteractionQuestFlagItemRow{},
		StaticActors: []staticstore.StaticActorContentStateRow{
			{EntityID: 9, Name: "VillageGuard", MapIndex: 1, X: 469300, Y: 964200, RaceNum: 20355, InteractionKind: "talk", InteractionRef: "npc:village_guard"},
		},
		RewardDrops: []staticstore.StaticActorRewardDropRow{
			{EntityID: 22, Position: 0, ItemVnum: 27001},
		},
		CombatProfiles:                []staticstore.StaticActorCombatProfileRow{},
		CombatProfileDeathRewardDrops: []staticstore.StaticActorCombatProfileDropRow{},
	}}
	mux := RegisterLocalStaticActorContentStateExportEndpoint(NewPprofMux("gamed"), exporter.Export)

	req := httptest.NewRequest(http.MethodGet, "/local/static-actors/exports/static-actor-content-state", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, rec.Code)
	}
	if exporter.calls != 1 {
		t.Fatalf("expected exporter to be called once, got %d", exporter.calls)
	}
	if contentType := rec.Header().Get("Content-Type"); !strings.Contains(contentType, "application/json") {
		t.Fatalf("expected application/json content type, got %q", contentType)
	}
	body := rec.Body.String()
	for _, want := range []string{`"migration_version":13`, `"migration_name":"static_actor_combat_profile_state"`, `"interaction_definitions":[`, `"merchant_catalog_entries":[`, `"quest_flag_reward_items":[`, `"quest_flag_consume_items":[`, `"static_actors":[`, `"reward_drops":[`, `"combat_profiles":[`, `"combat_profile_death_reward_drops":[`, `"ref":"npc:village_guard"`, `"entity_id":9`, `"item_vnum":27001`} {
		if !strings.Contains(body, want) {
			t.Fatalf("expected static actor content-state export body to contain %s, got %s", want, body)
		}
	}
	if strings.Contains(body, "CREATE TABLE") || strings.Contains(body, "DROP TABLE") {
		t.Fatalf("static actor content-state export endpoint must not expose SQL, got %s", body)
	}
}

func TestLocalStaticActorContentStateExportEndpointRejectsNonLoopbackRemoteAddr(t *testing.T) {
	exporter := &stubStaticActorContentStateExporter{export: staticstore.StaticActorContentStateExport{MigrationVersion: 13}}
	mux := RegisterLocalStaticActorContentStateExportEndpoint(NewPprofMux("gamed"), exporter.Export)

	req := httptest.NewRequest(http.MethodGet, "/local/static-actors/exports/static-actor-content-state", nil)
	req.RemoteAddr = "198.51.100.10:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected status %d, got %d", http.StatusForbidden, rec.Code)
	}
	if exporter.calls != 0 {
		t.Fatalf("expected exporter not to be called, got %d", exporter.calls)
	}
}

func TestLocalStaticActorContentStateExportEndpointRejectsWrongMethod(t *testing.T) {
	exporter := &stubStaticActorContentStateExporter{export: staticstore.StaticActorContentStateExport{MigrationVersion: 8}}
	mux := RegisterLocalStaticActorContentStateExportEndpoint(NewPprofMux("gamed"), exporter.Export)

	req := httptest.NewRequest(http.MethodPost, "/local/static-actors/exports/static-actor-content-state", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected status %d, got %d", http.StatusMethodNotAllowed, rec.Code)
	}
	if exporter.calls != 0 {
		t.Fatalf("expected exporter not to be called, got %d", exporter.calls)
	}
}

func TestLocalStaticActorContentStateExportEndpointReportsExporterFailure(t *testing.T) {
	exporter := &stubStaticActorContentStateExporter{err: errStubMigrationStatusInvalid}
	mux := RegisterLocalStaticActorContentStateExportEndpoint(NewPprofMux("gamed"), exporter.Export)

	req := httptest.NewRequest(http.MethodGet, "/local/static-actors/exports/static-actor-content-state", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusConflict {
		t.Fatalf("expected status %d, got %d", http.StatusConflict, rec.Code)
	}
	if exporter.calls != 1 {
		t.Fatalf("expected exporter to be called once, got %d", exporter.calls)
	}
}

func TestLocalBootstrapGroundItemStateExportEndpointReturnsLoopbackJSON(t *testing.T) {
	count := uint16(2)
	gold := uint32(250)
	exporter := &stubBootstrapGroundItemStateExporter{export: worldruntime.BootstrapGroundItemStateExport{
		MigrationVersion: worldruntime.BootstrapGroundItemStateMigrationVersion,
		MigrationName:    worldruntime.BootstrapGroundItemStateMigrationName,
		GroundItems: []worldruntime.BootstrapGroundItemStateRow{
			{VID: 0x0700002c, Vnum: 3001, ItemCount: &count, OwnerLogin: "ground-export-owner", OwnerCharacterID: 0x010301ad, OwnerVID: 0x020401ad, OwnerName: "GroundExportOwner", MapIndex: 1, X: 1200, Y: 2200, PickupRange: 450},
			{VID: 0x0700002d, Vnum: 1, GoldAmount: &gold, OwnerLogin: "ground-export-owner", OwnerCharacterID: 0x010301ad, OwnerVID: 0x020401ad, OwnerName: "GroundExportOwner", MapIndex: 1, X: 1200, Y: 2200, PickupRange: 750},
		},
	}}
	mux := RegisterLocalBootstrapGroundItemStateExportEndpoint(NewPprofMux("gamed"), exporter.Export)

	req := httptest.NewRequest(http.MethodGet, "/local/ground-items/exports/bootstrap-ground-item-state", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d body=%s", rec.Code, rec.Body.String())
	}
	if exporter.calls != 1 {
		t.Fatalf("expected exporter to be called once, got %d", exporter.calls)
	}
	body := rec.Body.String()
	for _, want := range []string{`"migration_version":10`, `"migration_name":"bootstrap_ground_item_state"`, `"ground_items"`, `"vid":117440556`, `"item_count":2`, `"gold_amount":250`, `"pickup_range":750`, `"owner_login":"ground-export-owner"`} {
		if !strings.Contains(body, want) {
			t.Fatalf("expected ground-item-state export body to contain %s, got %s", want, body)
		}
	}
}

func TestLocalBootstrapGroundItemStateExportEndpointWinsOverGroundItemSubtreeLookup(t *testing.T) {
	exporter := &stubBootstrapGroundItemStateExporter{export: worldruntime.BootstrapGroundItemStateExport{MigrationVersion: worldruntime.BootstrapGroundItemStateMigrationVersion, MigrationName: worldruntime.BootstrapGroundItemStateMigrationName, GroundItems: []worldruntime.BootstrapGroundItemStateRow{}}}
	mux := RegisterLocalGroundItemEndpoint(NewPprofMux("gamed"), func(uint32) (any, bool) {
		t.Fatal("ground-item by-VID lookup should not handle the migration export route")
		return nil, false
	})
	mux = RegisterLocalBootstrapGroundItemStateExportEndpoint(mux, exporter.Export)

	req := httptest.NewRequest(http.MethodGet, "/local/ground-items/exports/bootstrap-ground-item-state", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d body=%s", rec.Code, rec.Body.String())
	}
	if exporter.calls != 1 {
		t.Fatalf("expected exporter to be called once, got %d", exporter.calls)
	}
}

func TestLocalBootstrapGroundItemStateExportEndpointRejectsNonLoopbackRemoteAddr(t *testing.T) {
	exporter := &stubBootstrapGroundItemStateExporter{export: worldruntime.BootstrapGroundItemStateExport{MigrationVersion: 10}}
	mux := RegisterLocalBootstrapGroundItemStateExportEndpoint(NewPprofMux("gamed"), exporter.Export)

	req := httptest.NewRequest(http.MethodGet, "/local/ground-items/exports/bootstrap-ground-item-state", nil)
	req.RemoteAddr = "198.51.100.10:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403, got %d", rec.Code)
	}
	if exporter.calls != 0 {
		t.Fatalf("expected exporter not to be called, got %d", exporter.calls)
	}
}

func TestLocalBootstrapGroundItemStateExportEndpointRejectsWrongMethod(t *testing.T) {
	exporter := &stubBootstrapGroundItemStateExporter{export: worldruntime.BootstrapGroundItemStateExport{MigrationVersion: 10}}
	mux := RegisterLocalBootstrapGroundItemStateExportEndpoint(NewPprofMux("gamed"), exporter.Export)

	req := httptest.NewRequest(http.MethodPost, "/local/ground-items/exports/bootstrap-ground-item-state", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected 405, got %d", rec.Code)
	}
	if exporter.calls != 0 {
		t.Fatalf("expected exporter not to be called, got %d", exporter.calls)
	}
}

func TestLocalBootstrapGroundItemStateExportEndpointReportsExporterFailure(t *testing.T) {
	exporter := &stubBootstrapGroundItemStateExporter{err: errStubMigrationStatusInvalid}
	mux := RegisterLocalBootstrapGroundItemStateExportEndpoint(NewPprofMux("gamed"), exporter.Export)

	req := httptest.NewRequest(http.MethodGet, "/local/ground-items/exports/bootstrap-ground-item-state", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusConflict {
		t.Fatalf("expected 409, got %d", rec.Code)
	}
	if exporter.calls != 1 {
		t.Fatalf("expected exporter to be called once, got %d", exporter.calls)
	}
}

func TestLocalBootstrapGroundItemStateQuarantineEndpointReturnsCanonicalJSON(t *testing.T) {
	count := uint16(2)
	gold := uint32(250)
	body, err := json.Marshal(worldruntime.BootstrapGroundItemStateExport{
		MigrationVersion: worldruntime.BootstrapGroundItemStateMigrationVersion,
		MigrationName:    worldruntime.BootstrapGroundItemStateMigrationName,
		GroundItems: []worldruntime.BootstrapGroundItemStateRow{
			{VID: 0x0700002d, Vnum: 1, GoldAmount: &gold, OwnerLogin: "ground-gold-owner", OwnerCharacterID: 0x0103019d, OwnerVID: 0x0204019d, OwnerName: "GroundGoldOwner", MapIndex: 42, X: 1200, Y: 2200, Z: 3, PickupRange: 750},
			{VID: 0x0700002c, Vnum: 3001, ItemCount: &count, OwnerLogin: "ground-item-owner", OwnerCharacterID: 0x0103019c, OwnerVID: 0x0204019c, OwnerName: "GroundItemOwner", MapIndex: 1, X: 1100, Y: 2100, Z: 2, PickupRange: 450},
		},
	})
	if err != nil {
		t.Fatalf("marshal quarantine body: %v", err)
	}

	mux := RegisterLocalBootstrapGroundItemStateQuarantineEndpoint(NewPprofMux("gamed"))
	req := httptest.NewRequest(http.MethodPost, "/local/ground-items/exports/bootstrap-ground-item-state/quarantine", bytes.NewReader(body))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d body=%s", http.StatusOK, rec.Code, rec.Body.String())
	}
	responseBody := rec.Body.String()
	for _, want := range []string{
		`"ground_item_count":2`,
		`"item_shaped_count":1`,
		`"gold_shaped_count":1`,
		`"vids":[117440556,117440557]`,
		`"migration_version":10`,
		`"migration_name":"bootstrap_ground_item_state"`,
		`"vid":117440556`,
		`"item_count":2`,
		`"gold_amount":250`,
	} {
		if !strings.Contains(responseBody, want) {
			t.Fatalf("expected quarantine response to contain %s, got %s", want, responseBody)
		}
	}
	if strings.Contains(responseBody, "CREATE TABLE") || strings.Contains(responseBody, "postgres://") {
		t.Fatalf("quarantine endpoint must not expose SQL or DSNs, got %s", responseBody)
	}
}

func TestLocalBootstrapGroundItemStateQuarantineEndpointRejectsNonLoopbackRemoteAddr(t *testing.T) {
	mux := RegisterLocalBootstrapGroundItemStateQuarantineEndpoint(NewPprofMux("gamed"))
	req := httptest.NewRequest(http.MethodPost, "/local/ground-items/exports/bootstrap-ground-item-state/quarantine", strings.NewReader(`{"migration_version":10,"migration_name":"bootstrap_ground_item_state","ground_items":[]}`))
	req.RemoteAddr = "198.51.100.10:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected status %d, got %d", http.StatusForbidden, rec.Code)
	}
}

func TestLocalBootstrapGroundItemStateQuarantineEndpointRejectsWrongMethod(t *testing.T) {
	mux := RegisterLocalBootstrapGroundItemStateQuarantineEndpoint(NewPprofMux("gamed"))
	req := httptest.NewRequest(http.MethodGet, "/local/ground-items/exports/bootstrap-ground-item-state/quarantine", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected status %d, got %d", http.StatusMethodNotAllowed, rec.Code)
	}
}

func TestLocalBootstrapGroundItemStateQuarantineEndpointRejectsInvalidExport(t *testing.T) {
	mux := RegisterLocalBootstrapGroundItemStateQuarantineEndpoint(NewPprofMux("gamed"))
	req := httptest.NewRequest(http.MethodPost, "/local/ground-items/exports/bootstrap-ground-item-state/quarantine", strings.NewReader(`{"migration_version":9,"migration_name":"bootstrap_ground_item_state","ground_items":[]}`))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusConflict {
		t.Fatalf("expected status %d, got %d", http.StatusConflict, rec.Code)
	}
}

func TestLocalBootstrapGroundItemStateQuarantineEndpointRejectsMalformedJSON(t *testing.T) {
	mux := RegisterLocalBootstrapGroundItemStateQuarantineEndpoint(NewPprofMux("gamed"))
	req := httptest.NewRequest(http.MethodPost, "/local/ground-items/exports/bootstrap-ground-item-state/quarantine", strings.NewReader(`{"migration_version":10`))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected status %d, got %d", http.StatusBadRequest, rec.Code)
	}
}

func TestNewPprofMuxDoesNotExposeLocalBootstrapGroundItemStateQuarantineByDefault(t *testing.T) {
	mux := NewPprofMux("authd")
	req := httptest.NewRequest(http.MethodPost, "/local/ground-items/exports/bootstrap-ground-item-state/quarantine", strings.NewReader(`{"migration_version":10,"migration_name":"bootstrap_ground_item_state","ground_items":[]}`))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected status %d, got %d", http.StatusNotFound, rec.Code)
	}
}

func TestNewPprofMuxDoesNotExposeLocalMigrationStatusByDefault(t *testing.T) {
	mux := NewPprofMux("authd")

	for _, tc := range []struct {
		method string
		path   string
	}{
		{method: http.MethodGet, path: "/local/db/migrations/status"},
		{method: http.MethodGet, path: "/local/db/drivers"},
		{method: http.MethodGet, path: "/local/db/migrations/plan?target_version=0"},
		{method: http.MethodGet, path: "/local/db/migrations/ledger-snapshot"},
		{method: http.MethodPost, path: "/local/db/migrations/plan-from-ledger-snapshot?target_version=0"},
		{method: http.MethodGet, path: "/local/account-store/exports/account-character-roster"},
		{method: http.MethodGet, path: "/local/account-store/exports/character-item-state"},
		{method: http.MethodGet, path: "/local/account-store/exports/character-point-state"},
		{method: http.MethodGet, path: "/local/login-tickets/exports/auth-login-ticket-handoff"},
		{method: http.MethodGet, path: "/local/quest-state/exports/character-quest-state"},
		{method: http.MethodGet, path: "/local/item-templates/exports/item-template-state"},
		{method: http.MethodGet, path: "/local/static-actors/exports/static-actor-content-state"},
		{method: http.MethodGet, path: "/local/ground-items/exports/bootstrap-ground-item-state"},
		{method: http.MethodPost, path: "/local/ground-items/exports/bootstrap-ground-item-state/quarantine"},
		{method: http.MethodGet, path: "/local/safebox-store/exports/character-safebox-state"},
		{method: http.MethodPost, path: "/local/safebox-store/exports/character-safebox-state/quarantine"},
	} {
		t.Run(tc.path, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, tc.path, nil)
			req.RemoteAddr = "127.0.0.1:12345"
			rec := httptest.NewRecorder()

			mux.ServeHTTP(rec, req)

			if rec.Code != http.StatusNotFound {
				t.Fatalf("expected status %d, got %d", http.StatusNotFound, rec.Code)
			}
		})
	}
}

func TestLocalStaticActorDeleteEndpointRejectsInvalidEntityID(t *testing.T) {
	remover := &stubStaticActorRemover{removed: true}
	mux := RegisterLocalStaticActorDeleteEndpoint(NewPprofMux("gamed"), remover.RemoveStaticActor)

	req := httptest.NewRequest(http.MethodDelete, "/local/static-actors/not-a-number", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected status %d, got %d", http.StatusBadRequest, rec.Code)
	}
	if remover.calls != 0 {
		t.Fatalf("expected static actor remover not to be called, got %d calls", remover.calls)
	}
}

type stubMigrationStatusPlanner struct {
	plan  dbmigrations.Plan
	err   error
	calls int
}

type stubMigrationCatalogProvider struct {
	summary dbmigrations.CatalogSummaryPayload
	err     error
	calls   int
}

type stubMigrationTargetPlanner struct {
	plan       dbmigrations.Plan
	err        error
	calls      int
	lastTarget int
}

type stubMigrationSnapshotPlanner struct {
	plan         dbmigrations.Plan
	err          error
	calls        int
	lastTarget   int
	lastSnapshot dbmigrations.LedgerSnapshot
}

type stubMigrationLedgerSnapshotter struct {
	snapshot dbmigrations.LedgerSnapshot
	err      error
	calls    int
}

type stubAccountCharacterRosterExporter struct {
	export accountstore.AccountCharacterRosterExport
	err    error
	calls  int
}

type stubCharacterItemStateExporter struct {
	export accountstore.CharacterItemStateExport
	err    error
	calls  int
}

type stubCharacterPointStateExporter struct {
	export accountstore.CharacterPointStateExport
	err    error
	calls  int
}

type stubCharacterMyShopUnitPricesExporter struct {
	export accountstore.CharacterMyShopUnitPricesExport
	err    error
	calls  int
}

type stubAuthLoginTicketHandoffExporter struct {
	export loginticket.AuthLoginTicketHandoffExport
	err    error
	calls  int
}

type stubItemTemplateStateExporter struct {
	export itemstore.ItemTemplateStateExport
	err    error
	calls  int
}

type stubStaticActorContentStateExporter struct {
	export staticstore.StaticActorContentStateExport
	err    error
	calls  int
}

type stubBootstrapGroundItemStateExporter struct {
	export worldruntime.BootstrapGroundItemStateExport
	err    error
	calls  int
}

var errStubMigrationStatusInvalid = errors.New("invalid migration status")

func (p *stubMigrationStatusPlanner) Plan() (dbmigrations.Plan, error) {
	p.calls++
	return p.plan, p.err
}

func (p *stubMigrationCatalogProvider) Catalog() (dbmigrations.CatalogSummaryPayload, error) {
	p.calls++
	return p.summary, p.err
}

func (p *stubMigrationTargetPlanner) PlanTarget(targetVersion int) (dbmigrations.Plan, error) {
	p.calls++
	p.lastTarget = targetVersion
	return p.plan, p.err
}

func (p *stubMigrationSnapshotPlanner) PlanSnapshot(snapshot dbmigrations.LedgerSnapshot, targetVersion int) (dbmigrations.Plan, error) {
	p.calls++
	p.lastTarget = targetVersion
	p.lastSnapshot = snapshot
	return p.plan, p.err
}

func (s *stubMigrationLedgerSnapshotter) Snapshot() (dbmigrations.LedgerSnapshot, error) {
	s.calls++
	return s.snapshot, s.err
}

func (e *stubAccountCharacterRosterExporter) Export() (accountstore.AccountCharacterRosterExport, error) {
	e.calls++
	return e.export, e.err
}

func (e *stubCharacterItemStateExporter) Export() (accountstore.CharacterItemStateExport, error) {
	e.calls++
	return e.export, e.err
}

func (e *stubCharacterPointStateExporter) Export() (accountstore.CharacterPointStateExport, error) {
	e.calls++
	return e.export, e.err
}

func (e *stubCharacterMyShopUnitPricesExporter) Export() (accountstore.CharacterMyShopUnitPricesExport, error) {
	e.calls++
	return e.export, e.err
}

func (e *stubAuthLoginTicketHandoffExporter) Export() (loginticket.AuthLoginTicketHandoffExport, error) {
	e.calls++
	return e.export, e.err
}

func (e *stubItemTemplateStateExporter) Export() (itemstore.ItemTemplateStateExport, error) {
	e.calls++
	return e.export, e.err
}

func (e *stubStaticActorContentStateExporter) Export() (staticstore.StaticActorContentStateExport, error) {
	e.calls++
	return e.export, e.err
}

func (e *stubBootstrapGroundItemStateExporter) Export() (worldruntime.BootstrapGroundItemStateExport, error) {
	e.calls++
	return e.export, e.err
}

type stubNoticeBroadcaster struct {
	delivered   int
	calls       int
	lastMessage string
}

func (b *stubNoticeBroadcaster) BroadcastNotice(message string) int {
	b.calls++
	b.lastMessage = message
	return b.delivered
}

type stubCharacterRelocator struct {
	relocated    bool
	calls        int
	lastName     string
	lastMapIndex uint32
	lastX        int32
	lastY        int32
}

func (r *stubCharacterRelocator) RelocateCharacter(name string, mapIndex uint32, x int32, y int32) bool {
	r.calls++
	r.lastName = name
	r.lastMapIndex = mapIndex
	r.lastX = x
	r.lastY = y
	return r.relocated
}

type stubConnectedCharactersSnapshotter struct {
	characters []map[string]any
	calls      int
}

func (s *stubConnectedCharactersSnapshotter) ConnectedCharacters() any {
	s.calls++
	return s.characters
}

type stubCharacterVisibilitySnapshotter struct {
	snapshots any
	calls     int
}

func (s *stubCharacterVisibilitySnapshotter) CharacterVisibility() any {
	s.calls++
	return s.snapshots
}

type stubMapOccupancySnapshotter struct {
	snapshots []map[string]any
	calls     int
}

func (s *stubMapOccupancySnapshotter) MapOccupancy() any {
	s.calls++
	return s.snapshots
}

type stubMapOccupancyLookup struct {
	snapshots    map[uint32]any
	calls        int
	lastMapIndex uint32
}

func (s *stubMapOccupancyLookup) MapOccupancy(mapIndex uint32) (any, bool) {
	s.calls++
	s.lastMapIndex = mapIndex
	value, ok := s.snapshots[mapIndex]
	return value, ok
}

type stubMapStaticActorsLookup struct {
	snapshots    map[uint32]any
	calls        int
	lastMapIndex uint32
}

func (s *stubMapStaticActorsLookup) MapStaticActors(mapIndex uint32) (any, bool) {
	s.calls++
	s.lastMapIndex = mapIndex
	value, ok := s.snapshots[mapIndex]
	return value, ok
}

type stubMapSpawnGroupsLookup struct {
	snapshots    map[uint32]any
	calls        int
	lastMapIndex uint32
}

func (s *stubMapSpawnGroupsLookup) MapSpawnGroups(mapIndex uint32) (any, bool) {
	s.calls++
	s.lastMapIndex = mapIndex
	value, ok := s.snapshots[mapIndex]
	return value, ok
}

type stubMapSpawnGroupLeashesLookup struct {
	snapshots    map[uint32]any
	calls        int
	lastMapIndex uint32
	lastRadius   int32
}

func (s *stubMapSpawnGroupLeashesLookup) MapSpawnGroupLeashes(mapIndex uint32, radius int32) (any, bool) {
	s.calls++
	s.lastMapIndex = mapIndex
	s.lastRadius = radius
	value, ok := s.snapshots[mapIndex]
	return value, ok
}

type stubMapStaticActorRespawnsLookup struct {
	snapshots    map[uint32]any
	calls        int
	lastMapIndex uint32
}

func (s *stubMapStaticActorRespawnsLookup) MapStaticActorRespawns(mapIndex uint32) (any, bool) {
	s.calls++
	s.lastMapIndex = mapIndex
	value, ok := s.snapshots[mapIndex]
	return value, ok
}

type stubMapSpawnGroupReturnStepsLookup struct {
	snapshots    map[uint32]any
	calls        int
	lastMapIndex uint32
}

func (s *stubMapSpawnGroupReturnStepsLookup) MapSpawnGroupReturnSteps(mapIndex uint32) (any, bool) {
	s.calls++
	s.lastMapIndex = mapIndex
	value, ok := s.snapshots[mapIndex]
	return value, ok
}

type stubMapSpawnGroupChaseStepsLookup struct {
	snapshots    map[uint32]any
	calls        int
	lastMapIndex uint32
}

func (s *stubMapSpawnGroupChaseStepsLookup) MapSpawnGroupChaseSteps(mapIndex uint32) (any, bool) {
	s.calls++
	s.lastMapIndex = mapIndex
	value, ok := s.snapshots[mapIndex]
	return value, ok
}

type stubMapSpawnGroupHomewardStepsLookup struct {
	snapshots    map[uint32]any
	calls        int
	lastMapIndex uint32
}

func (s *stubMapSpawnGroupHomewardStepsLookup) MapSpawnGroupHomewardSteps(mapIndex uint32) (any, bool) {
	s.calls++
	s.lastMapIndex = mapIndex
	value, ok := s.snapshots[mapIndex]
	return value, ok
}

type stubMapGroundItemsLookup struct {
	snapshots    []map[string]any
	ok           bool
	calls        int
	lastMapIndex uint32
}

func (s *stubMapGroundItemsLookup) MapGroundItems(mapIndex uint32) (any, bool) {
	s.calls++
	s.lastMapIndex = mapIndex
	if !s.ok && s.snapshots == nil {
		return nil, false
	}
	return s.snapshots, true
}

type stubMapCombatTargetsLookup struct {
	snapshots    map[uint32]any
	calls        int
	lastMapIndex uint32
}

func (s *stubMapCombatTargetsLookup) MapCombatTargets(mapIndex uint32) (any, bool) {
	s.calls++
	s.lastMapIndex = mapIndex
	value, ok := s.snapshots[mapIndex]
	return value, ok
}

type stubRuntimeConfigSnapshotter struct {
	snapshot map[string]any
	calls    int
}

func (s *stubRuntimeConfigSnapshotter) RuntimeConfig() any {
	s.calls++
	return s.snapshot
}

type stubPersistenceStatusSnapshotter struct {
	snapshot map[string]any
	calls    int
}

func (s *stubPersistenceStatusSnapshotter) PersistenceStatus() any {
	s.calls++
	return s.snapshot
}

type stubListSnapshotter struct {
	snapshots []map[string]any
	calls     int
}

func (s *stubListSnapshotter) Snapshot() any {
	s.calls++
	return s.snapshots
}

type stubNamedSnapshotter struct {
	snapshots map[string]any
	calls     int
	lastName  string
}

func (s *stubNamedSnapshotter) Snapshot(name string) (any, bool) {
	s.calls++
	s.lastName = name
	value, ok := s.snapshots[name]
	return value, ok
}

type stubStaticActorSnapshotter struct {
	actors []map[string]any
	calls  int
}

func (s *stubStaticActorSnapshotter) StaticActors() any {
	s.calls++
	return s.actors
}

type stubStaticActorLookup struct {
	actors       map[uint64]any
	calls        int
	lastEntityID uint64
}

func (s *stubStaticActorLookup) StaticActor(entityID uint64) (any, bool) {
	s.calls++
	s.lastEntityID = entityID
	actor, ok := s.actors[entityID]
	return actor, ok
}

type stubStaticActorRegistrar struct {
	actor               map[string]any
	registered          bool
	calls               int
	lastName            string
	lastMapIndex        uint32
	lastX               int32
	lastY               int32
	lastRaceNum         uint32
	lastInteractionKind string
	lastInteractionRef  string
	lastCombatProfile   string
}

func (r *stubStaticActorRegistrar) RegisterStaticActor(name string, mapIndex uint32, x int32, y int32, raceNum uint32, interactionKind string, interactionRef string, combatProfile string) (any, bool) {
	r.calls++
	r.lastName = name
	r.lastMapIndex = mapIndex
	r.lastX = x
	r.lastY = y
	r.lastRaceNum = raceNum
	r.lastInteractionKind = interactionKind
	r.lastInteractionRef = interactionRef
	r.lastCombatProfile = combatProfile
	return r.actor, r.registered
}

type stubStaticActorUpdater struct {
	actor               map[string]any
	updated             bool
	calls               int
	lastEntityID        uint64
	lastName            string
	lastMapIndex        uint32
	lastX               int32
	lastY               int32
	lastRaceNum         uint32
	lastInteractionKind string
	lastInteractionRef  string
	lastCombatProfile   string
}

func (r *stubStaticActorUpdater) UpdateStaticActor(entityID uint64, name string, mapIndex uint32, x int32, y int32, raceNum uint32, interactionKind string, interactionRef string, combatProfile string) (any, bool) {
	r.calls++
	r.lastEntityID = entityID
	r.lastName = name
	r.lastMapIndex = mapIndex
	r.lastX = x
	r.lastY = y
	r.lastRaceNum = raceNum
	r.lastInteractionKind = interactionKind
	r.lastInteractionRef = interactionRef
	r.lastCombatProfile = combatProfile
	return r.actor, r.updated
}

type stubStaticActorRemover struct {
	actor        map[string]any
	removed      bool
	calls        int
	lastEntityID uint64
}

func (r *stubStaticActorRemover) RemoveStaticActor(entityID uint64) (any, bool) {
	r.calls++
	r.lastEntityID = entityID
	return r.actor, r.removed
}

type stubRelocationPreviewer struct {
	preview      map[string]any
	found        bool
	calls        int
	lastName     string
	lastMapIndex uint32
	lastX        int32
	lastY        int32
}

func (p *stubRelocationPreviewer) PreviewRelocation(name string, mapIndex uint32, x int32, y int32) (any, bool) {
	p.calls++
	p.lastName = name
	p.lastMapIndex = mapIndex
	p.lastX = x
	p.lastY = y
	return p.preview, p.found
}

type stubCharacterTransferer struct {
	result       map[string]any
	found        bool
	calls        int
	lastName     string
	lastMapIndex uint32
	lastX        int32
	lastY        int32
}

func (t *stubCharacterTransferer) TransferCharacter(name string, mapIndex uint32, x int32, y int32) (any, bool) {
	t.calls++
	t.lastName = name
	t.lastMapIndex = mapIndex
	t.lastX = x
	t.lastY = y
	return t.result, t.found
}
func TestLocalGroundItemLookupAndQuarantineRoutesCoexist(t *testing.T) {
	mux := NewPprofMux("gamed")
	RegisterLocalGroundItemEndpoint(mux, func(vid uint32) (any, bool) {
		if vid != 44 {
			return nil, false
		}
		return map[string]any{"vid": vid}, true
	})
	RegisterLocalBootstrapGroundItemStateQuarantineEndpoint(mux)
	for _, tc := range []struct {
		method, path string
		want         int
	}{
		{http.MethodGet, "/local/ground-items/44", http.StatusOK},
		{http.MethodPost, "/local/ground-items/exports/bootstrap-ground-item-state/quarantine", http.StatusBadRequest},
		{http.MethodGet, "/local/ground-items/exports/bootstrap-ground-item-state/quarantine", http.StatusMethodNotAllowed},
	} {
		req := httptest.NewRequest(tc.method, tc.path, nil)
		req.RemoteAddr = "127.0.0.1:12345"
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != tc.want {
			t.Errorf("%s %s: status %d, want %d", tc.method, tc.path, rec.Code, tc.want)
		}
	}
}

func TestLocalGroundItemEndpointReturnsExactGroundSnapshotForLoopbackGet(t *testing.T) {
	snapshot := worldruntime.GroundItemSnapshot{VID: 0x0700002e, Vnum: 3002, Count: 3, OwnerName: "GroundOwner", MapIndex: 1, X: 1200, Y: 2200}
	mux := RegisterLocalGroundItemEndpoint(NewPprofMux("gamed"), func(vid uint32) (any, bool) {
		if vid != snapshot.VID {
			return nil, false
		}
		return snapshot, true
	})

	req := httptest.NewRequest(http.MethodGet, "/local/ground-items/117440558", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, rec.Code)
	}
	if contentType := rec.Header().Get("Content-Type"); !strings.Contains(contentType, "application/json") {
		t.Fatalf("expected application/json content type, got %q", contentType)
	}
	body, err := io.ReadAll(rec.Body)
	if err != nil {
		t.Fatalf("read response body: %v", err)
	}
	if !strings.Contains(string(body), `"vid":117440558`) || !strings.Contains(string(body), `"vnum":3002`) || !strings.Contains(string(body), `"owner_name":"GroundOwner"`) {
		t.Fatalf("unexpected JSON response body %q", string(body))
	}
}

func TestLocalGroundItemEndpointAcceptsHexVID(t *testing.T) {
	snapshot := worldruntime.GroundItemSnapshot{VID: 0x0700002e, Vnum: 3002, Count: 3, OwnerName: "GroundOwner", MapIndex: 1, X: 1200, Y: 2200}
	mux := RegisterLocalGroundItemEndpoint(NewPprofMux("gamed"), func(vid uint32) (any, bool) {
		if vid != snapshot.VID {
			t.Fatalf("expected hex VID to decode as %d, got %d", snapshot.VID, vid)
		}
		return snapshot, true
	})

	req := httptest.NewRequest(http.MethodGet, "/local/ground-items/0x0700002e", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, rec.Code)
	}
	body, err := io.ReadAll(rec.Body)
	if err != nil {
		t.Fatalf("read response body: %v", err)
	}
	if !strings.Contains(string(body), `"vid":117440558`) || !strings.Contains(string(body), `"owner_name":"GroundOwner"`) {
		t.Fatalf("unexpected JSON response body %q", string(body))
	}
}

func TestLocalGroundItemEndpointRejectsInvalidVID(t *testing.T) {
	mux := RegisterLocalGroundItemEndpoint(NewPprofMux("gamed"), func(uint32) (any, bool) {
		t.Fatal("ground item lookup should not be called for invalid VID")
		return nil, false
	})

	req := httptest.NewRequest(http.MethodGet, "/local/ground-items/not-a-vid", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected status %d, got %d", http.StatusBadRequest, rec.Code)
	}
}

func TestLocalGroundItemEndpointRejectsNonLoopbackRemoteAddr(t *testing.T) {
	mux := RegisterLocalGroundItemEndpoint(NewPprofMux("gamed"), func(uint32) (any, bool) {
		t.Fatal("ground item lookup should not be called for non-loopback callers")
		return nil, false
	})

	req := httptest.NewRequest(http.MethodGet, "/local/ground-items/117440558", nil)
	req.RemoteAddr = "198.51.100.10:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected status %d, got %d", http.StatusForbidden, rec.Code)
	}
}

func TestLocalGroundItemEndpointReturnsNotFoundForMissingVID(t *testing.T) {
	mux := RegisterLocalGroundItemEndpoint(NewPprofMux("gamed"), func(uint32) (any, bool) {
		return nil, false
	})

	req := httptest.NewRequest(http.MethodGet, "/local/ground-items/117440558", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected status %d, got %d", http.StatusNotFound, rec.Code)
	}
}
