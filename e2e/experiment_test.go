//go:build e2e

package e2e

import (
	"crypto/rand"
	"net/http"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	analyticsv1 "github.com/tsutsumi389/nakamise-contracts/gen/go/nakamise/analytics/v1"

	"github.com/tsutsumi389/nakamise-platform/local"
)

// A/Bテストを始めると、購入画面がブラウザーを振り分けて、見た人を1回だけ数えることを確かめる。
func TestExperiment(t *testing.T) {
	t.Parallel()
	ctx, seen := t.Context(), openShop(t, 1)
	admin, err := local.Admin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	const target = analyticsv1.ExperimentTarget_EXPERIMENT_TARGET_HOME_SHELVES
	list := must[analyticsv1.ListExperimentsResponse](t)(admin.Experiments.ListExperiments(ctx, connect.NewRequest(&analyticsv1.ListExperimentsRequest{})))
	for _, e := range list.GetExperiments() {
		if e.GetTarget() == target && e.GetState() != analyticsv1.ExperimentState_EXPERIMENT_STATE_FINISHED {
			t.Skip("この場所では、ほかの実験を行っています")
		}
	}
	var before analyticsv1.ExperimentVariant
	for _, s := range must[analyticsv1.ListExperimentTargetsResponse](t)(admin.Experiments.ListExperimentTargets(ctx, connect.NewRequest(&analyticsv1.ListExperimentTargetsRequest{}))).GetTargets() {
		if s.GetTarget() == target {
			before = s.GetCurrent()
		}
	}
	id := must[analyticsv1.StartExperimentResponse](t)(admin.Experiments.StartExperiment(ctx, connect.NewRequest(&analyticsv1.StartExperimentRequest{
		Target: target, Name: "通しの確認", IdempotencyKey: rand.Text(),
	}))).GetExperiment().GetId()
	finish := func() (*connect.Response[analyticsv1.FinishExperimentResponse], error) {
		return admin.Experiments.FinishExperiment(ctx, connect.NewRequest(&analyticsv1.FinishExperimentRequest{ExperimentId: id, Adopt: before}))
	}
	defer func() { _, _ = finish() }() // 途中で失敗しても、手元の見せ方を残さない

	post := func(path, body string, cookies ...string) []*http.Cookie {
		t.Helper()
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, local.Storefront+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Sec-Fetch-Site", "same-origin")
		req.Header.Set("Cookie", strings.Join(cookies, "; "))
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		if res.StatusCode != http.StatusNoContent {
			t.Fatalf("%s: %d", path, res.StatusCode)
		}
		return res.Cookies()
	}
	var trial string
	eventually(t, "購入画面が実験を知り、番号を作る", 30*time.Second, func() (bool, error) {
		for _, c := range post("/viewed/record", seen.product) {
			if strings.HasSuffix(c.Name, "storefront-trial") {
				trial = c.Name + "=" + c.Value
			}
		}
		return trial != "", nil
	})
	visitors := func(r *analyticsv1.ExperimentResult) int64 { return r.GetA().GetVisitors() + r.GetB().GetVisitors() }
	// ほかの場所の実験があると、この実験を知る前に番号ができる。知るまでの記録は残らないので、数えられるまで送る。
	eventually(t, "見た人を数える", 30*time.Second, func() (bool, error) {
		post("/experiments/record", id, trial)
		res, err := admin.Experiments.GetExperiment(ctx, connect.NewRequest(&analyticsv1.GetExperimentRequest{ExperimentId: id}))
		if err != nil {
			return false, err
		}
		return visitors(res.Msg.GetResult()) > 0, nil
	})
	post("/experiments/record", id, trial)
	post("/experiments/record", id) // 番号のないブラウザーは数えない
	res := must[analyticsv1.FinishExperimentResponse](t)(finish())
	if n := visitors(res.GetResult()); n != 1 {
		t.Fatalf("見た人は %d 人", n)
	}
}
