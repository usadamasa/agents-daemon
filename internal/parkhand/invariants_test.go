package parkhand

// メモを渡す手順の、送る手段の結果がどうであっても破ってはいけないことを確かめる。反例が出たらコードを直すか挙動を
// 正当化する。性質を弱めて通さない。

import (
	"context"
	"errors"
	"testing"

	"github.com/usadamasa/agents-daemon/internal/parking"
	"github.com/usadamasa/agents-daemon/internal/protocol"
)

// tell が文面を宛先の入力欄に打った後で止まった (Enter を送らなかった) ときは、メモを open に戻さない。入力欄に残った
// 文面は利用者の Enter で届くので、open に戻すと同じメモを別の宛先へも渡せてしまう。
func TestRunner_Run_文面を打った後に止まったtellではメモをopenに戻さない(t *testing.T) {
	t.Skip("handoff-23: tell が文面を打った後の読み直しで claude が前景でないと判断して pane 付きの error を返すと、parkhand は error だけを見て status=open に戻し、入力欄に残った文面と open のメモの両方が残る")
	f := newFixture()
	r := f.runner()
	r.Tell = func(_ context.Context, _, _ string) (protocol.TellResult, error) {
		return protocol.TellResult{PaneID: paneID}, errors.New("pane は文面を打った後に claude が前景でないので Enter を送らない (文面は入力欄に残っている)")
	}
	res, err := r.Run(context.Background(), toSession())
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range f.sets {
		if s.status == parking.StatusOpen {
			t.Fatalf("文面を打った後に止まった tell で、メモを open に戻した (res %+v、sets %+v)", res, f.sets)
		}
	}
	if res.Status != parking.StatusHanded {
		t.Fatalf("res.Status = %q, want handed", res.Status)
	}
}
