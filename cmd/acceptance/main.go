package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"

	"ferryshadow/internal/acceptance"
)

func main() {
	n := flag.Int("n", 300000, "fixed-seed request count for the buggy acceptance pass")
	seed := flag.Int64("seed", 20261127, "fixed random seed")
	asJSON := flag.Bool("json", false, "print full result as JSON")
	flag.Parse()

	res := acceptance.Run(*n, *seed)
	if *asJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(res)
	} else {
		fmt.Printf("\n== 轮渡 shadow acceptance (n=%d seed=%d elapsed=%s) ==\n", res.N, res.Seed, res.Elapsed)
		fmt.Printf("线上响应与关闭比对逐个一致: %v (mismatches=%d)\n", res.IdentityOK, res.IdentityMismatches)
		fmt.Printf("埋点检出: %d/%d; 共同特征全部命中: %v; +1 元固定差规律: %v\n",
			countFound(res.Findings), len(res.Findings), res.AllFeaturesFound, res.ConstantOneYuanFound)
		for _, f := range res.Findings {
			mark := "OK "
			if !f.Found || !f.FeatureFound {
				mark = "FAIL"
			}
			fmt.Printf("  [%s] %s field=%s count=%d feature=%v\n", mark, f.ID, f.ExpectedField, f.Count, f.FeatureFound)
		}
		fmt.Printf("干净 Profile 差异数(必须为0): %d; 已忽略噪声字段: %d; 噪声误报: %v\n",
			res.CleanDiffRequests, res.CleanNoiseIgnored, res.NoiseFalsePositive)
		fmt.Printf("New 挂死隔离: %d 请求线上总耗时=%s max=%s responsesOK=%v threshold=%v drop=%d timeout=%d\n",
			res.Isolation.Requests, res.Isolation.OnlineTotal, res.Isolation.OnlineMax,
			res.Isolation.ResponsesOK, res.Isolation.UnderThreshold, res.Isolation.Dropped, res.Isolation.Timeouts)
		fmt.Printf("Hub bug pass: submitted=%d completed=%d dropped=%d\n", res.BugHub.Submitted, res.BugHub.Completed, res.BugHub.Dropped)
	}

	ok := res.IdentityOK &&
		res.AllBugsFound &&
		res.AllFeaturesFound &&
		res.ConstantOneYuanFound &&
		res.CleanDiffRequests == 0 &&
		res.NoiseFalsePositive &&
		res.Isolation.ResponsesOK &&
		res.Isolation.UnderThreshold &&
		res.BugHub.Dropped == 0
	if !ok {
		fmt.Println("ACCEPTANCE FAILED")
		os.Exit(1)
	}
	fmt.Println("ACCEPTANCE PASSED")
}

func countFound(fs []acceptance.Finding) int {
	n := 0
	for _, f := range fs {
		if f.Found {
			n++
		}
	}
	return n
}
