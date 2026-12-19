package accounts

import (
	"encoding/base64"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func fakeJWT(exp time.Time) string {
	claims := base64.RawURLEncoding.EncodeToString([]byte(fmt.Sprintf(`{"exp":%d}`, exp.Unix())))
	return "eyJhbGciOiJub25lIn0." + claims + ".sig"
}

func TestRefreshAccountExchangedOnceUnderConcurrency(t *testing.T) {
	pool := NewPool(nil)
	var exchanges atomic.Int32
	exchange := func() (*Account, error) {
		exchanges.Add(1)
		time.Sleep(10 * time.Millisecond)
		return NewAccount("a", TypeFree, fakeJWT(time.Now().Add(time.Hour))), nil
	}
	var wg sync.WaitGroup
	for range 20 {
		wg.Go(func() {
			if _, err := pool.GetOrCreateRefreshAccount("refresh", "", exchange); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if n := exchanges.Load(); n != 1 {
		t.Fatalf("exchanges = %d, want 1", n)
	}

	// 上游 401 后必须重新兑换
	acct, _ := pool.GetOrCreateRefreshAccount("refresh", "", exchange)
	pool.ReportFailure(acct)
	if _, err := pool.GetOrCreateRefreshAccount("refresh", "", exchange); err != nil {
		t.Fatal(err)
	}
	if n := exchanges.Load(); n != 2 {
		t.Fatalf("exchanges after failure = %d, want 2", n)
	}
}

func TestRefreshAccountReexchangesExpiredTokenAndDoesNotCacheErrors(t *testing.T) {
	pool := NewPool(nil)
	calls := 0
	expired := func() (*Account, error) {
		calls++
		return NewAccount("a", TypeFree, fakeJWT(time.Now().Add(-time.Hour))), nil
	}
	for range 2 {
		if _, err := pool.GetOrCreateRefreshAccount("expired", "", expired); err != nil {
			t.Fatal(err)
		}
	}
	if calls != 2 {
		t.Fatalf("expired token reused: calls = %d", calls)
	}

	boom := errors.New("boom")
	if _, err := pool.GetOrCreateRefreshAccount("bad", "", func() (*Account, error) { return nil, boom }); !errors.Is(err, boom) {
		t.Fatalf("err = %v", err)
	}
	if _, err := pool.GetOrCreateRefreshAccount("bad", "", expired); err != nil {
		t.Fatalf("error was cached: %v", err)
	}
}

func TestTempAccountsAreIsolatedPerTeam(t *testing.T) {
	pool := NewPool(nil)
	a := pool.GetOrCreateTeamAccount("eyJtoken", "team-a", "", "")
	b := pool.GetOrCreateTeamAccount("eyJtoken", "team-b", "", "")
	if a == b || a.TeamUserID != "team-a" || b.TeamUserID != "team-b" {
		t.Fatalf("teams share an account: %p %p", a, b)
	}
	if again := pool.GetOrCreateTeamAccount("eyJtoken", "team-a", "", ""); again != a {
		t.Fatal("same credential should reuse its account")
	}
}

func TestDeviceAccountSharesClientNotState(t *testing.T) {
	pool := NewPool(nil)
	const id = "00000000-0000-0000-0000-000000000001"
	a, err := pool.GetOrCreateDeviceAccount(id)
	if err != nil {
		t.Fatal(err)
	}
	a.Token = "rotated"
	b, _ := pool.GetOrCreateDeviceAccount(id)
	if b.Token != id {
		t.Fatalf("token mutation leaked: %q", b.Token)
	}
	if a.Client != b.Client {
		t.Fatal("client should be reused")
	}
}

func TestEvictIdleTempAccounts(t *testing.T) {
	pool := NewPool(nil)
	a := pool.GetOrCreateTempAccount("eyJtoken", "", "")
	pool.evictIdleTempAccounts(time.Hour)
	if pool.GetOrCreateTempAccount("eyJtoken", "", "") != a {
		t.Fatal("active account evicted")
	}
	time.Sleep(2 * time.Millisecond)
	pool.evictIdleTempAccounts(time.Millisecond)
	if pool.GetOrCreateTempAccount("eyJtoken", "", "") == a {
		t.Fatal("idle account not evicted")
	}
}

func TestHealthCheckReplacesInsteadOfMutating(t *testing.T) {
	acct := NewAccount("id", TypeFree, "old")
	acct.Status = StatusActive
	pool := NewPool([]*Account{acct})
	pool.ReportFailure(acct)

	pool.runHealthCheck(func(a *Account) bool { return false })
	if _, err := pool.Acquire(TypeFree); err == nil {
		t.Fatal("failed renewal must stay expired")
	}
	pool.runHealthCheck(func(a *Account) bool { a.Token = "new"; return true })
	got, err := pool.Acquire(TypeFree)
	if err != nil || got.Token != "new" {
		t.Fatalf("got %+v, %v", got, err)
	}
	if acct.Token != "old" {
		t.Fatal("account held by in-flight requests was mutated")
	}
}
