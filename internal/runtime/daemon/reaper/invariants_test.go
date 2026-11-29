package reaper

// 起こした session の後片付けの、利用者の操作と交錯しても破ってはいけないことを確かめる。反例が出たらコードを直すか
// 挙動を正当化する。性質を弱めて通さない。

import (
	"context"
	"testing"
	"time"
)

// racingClient は block を数えた直後に、利用者がその session へ block を足す多重化ツール。
type racingClient struct {
	blocks map[string]int
	// added は数えた直後に block を足した session。
	added map[string]bool
	// killedWith は閉じた session と、閉じた時点の block の数。
	killedWith map[string]int
}

func (c *racingClient) SessionBlocks(_ context.Context, sessionID string) (int, bool, error) {
	n, ok := c.blocks[sessionID]
	if ok && n == 0 && !c.added[sessionID] {
		// 数え終えた後、閉じる前に、利用者が手でタブを開く (または spawn の session 指定で NewWindow が通る)。
		c.added[sessionID] = true
		c.blocks[sessionID]++
	}
	return n, ok, nil
}

func (c *racingClient) SessionKill(_ context.Context, sessionID string) error {
	c.killedWith[sessionID] = c.blocks[sessionID]
	delete(c.blocks, sessionID)
	return nil
}

// Reap が閉じる session には、閉じる時点で block が無い (数えてから閉じるまでに足された block ごと閉じない)。
func TestReap_閉じるsessionには閉じる時点でblockが無い(t *testing.T) {
	t.Skip("block が 0 の起こした session を Reap が数えた後、閉じる前に利用者がその session へタブを開くと、足されたタブごと閉じる。閉じる直前に数え直して窓を狭めたが、rex に「block が無ければ閉じる」条件付きの kill が無いので、数え直しから SessionKill までの間に足されたタブは閉じうる (この fake は 1 回目の数えた後にしか足さないので数え直しで通るが、窓は閉じていない)")
	const sessionID = "session:spawned"
	c := &racingClient{blocks: map[string]int{sessionID: 0}, added: map[string]bool{}, killedWith: map[string]int{}}
	p, _ := newReaper(t, c, sessionID)
	p.Reap(context.Background(), time.Now())
	if !c.added[sessionID] {
		t.Fatal("数えた後に block を足せなかった (継ぎ目を見直す)")
	}
	if n, killed := c.killedWith[sessionID]; killed && n > 0 {
		t.Fatalf("session %s を block が %d 個ある状態で閉じた", sessionID, n)
	}
}
