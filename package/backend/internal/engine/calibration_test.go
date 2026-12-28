package engine

import (
	"log/slog"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"postpock/internal/events"
	"postpock/internal/tasks"
)

// Cross-language retrieval uses the production dimensions, including the
// normalized 1024-value prefix of the two 4B exports.
var passages = [][2]string{
	{"深夜の電車に乗り遅れた", "错过末班地铁后，车站外还有通宵巴士和出租车。"},
	{"Which lens is good for close-up photos of flowers?", "花の接写にはマクロレンズがおすすめです。花びらの水滴まで鮮明に写ります。"},
	{"如何做松软的面包？", "Let the yeast dough rise twice for a soft, fluffy loaf."},
	{"What's the best season to see cherry blossoms?", "京都的樱花通常在三月底到四月初盛开。"},
	{"山頂から見た日の出", "I climbed the mountain before dawn and watched the sun rise over the clouds."},
	{"修好自行车漏气的轮胎", "自転車のパンク修理にはチューブの穴を探し、ゴムパッチを貼ります。"},
	{"図書館で本を返す方法", "图书馆关门后，请把借阅的书籍投入门口的还书箱。"},
	{"Why does my cat purr?", "猫が喉をゴロゴロ鳴らすのは、安心しているときによく見られます。"},
	{"烘焙咖啡豆的温度", "A light coffee roast ends around 200 degrees Celsius just after first crack."},
}

// Use images and their existing compressed, resized or rotated variants
// from the project's pinned x/image dependency. No network or user data.
var pictures = []struct {
	subject           string
	original, variant string
	caption           [3]string
}{
	{"rose", "yellow_rose.png", "yellow_rose.lossy.webp", [3]string{"一朵带水珠的黄玫瑰", "水滴のついた黄色いバラ", "a yellow rose with droplets on its petals"}},
	{"talk", "video-001.png", "video-001.lossy.webp", [3]string{"两位穿黑衣的男子在台上演讲", "ステージで発表する黒いシャツの男性二人", "two men in black shirts giving a presentation"}},
	{"plush", "blue-purple-pink-large.png", "blue-purple-pink.png", [3]string{"并排的蓝紫粉三个毛绒玩具", "青と紫とピンクのぬいぐるみが三つ並んでいる", "three blue purple and pink plush toys in a row"}},
	{"plush", "go-turns-two-280x360.jpeg", "go-turns-two-down-bl.png", [3]string{"坐在红色垫子上的蓝色毛绒玩具", "赤い台に座っている青いぬいぐるみ", "one blue stuffed animal on a red surface"}},
	{"penguin", "tux.png", "tux-rotate-bl.png", [3]string{"黄脚的卡通企鹅", "黄色い足のペンギンのイラスト", "a cartoon penguin with yellow feet"}},
	{"drawing", "gopher-doc.8bpp.png", "gopher-doc.4bpp.png", [3]string{"戴学士帽的动物黑白简笔画", "卒業帽をかぶった動物の白黒の線画", "a black and white drawing of an animal in a graduation cap"}},
}

func TestCalibrateSearch(t *testing.T) {
	base := offlineDir(t)
	e := New("../../bin/dependence/onnxruntime.dll", 8, tasks.New(8, &events.Bus{}, slog.Default()))
	defer e.Close()
	for _, spec := range offline {
		t.Run(spec.ID, func(t *testing.T) {
			spec.Dir = filepath.Join(base, spec.Dir)
			defer e.Unload(spec.Kind)
			encode := func(in Input) []float32 {
				t.Helper()
				v, err := e.Encode(t.Context(), spec, in)
				if err != nil || len(v) != spec.Dimension {
					t.Fatalf("encode: %v (%d dimensions)", err, len(v))
				}
				return v
			}
			var queries, docs [][]float32
			if spec.Kind == "text" {
				for _, pair := range passages {
					queries = append(queries, encode(Input{Text: pair[0], Query: true}))
					docs = append(docs, encode(Input{Text: pair[1]}))
				}
				calibrate(t, "meaning", queries, docs, 43)
				return
			}
			path, err := exec.CommandContext(t.Context(), "go", "list", "-m", "-f", "{{.Dir}}", "golang.org/x/image").Output()
			if err != nil {
				t.Fatal(err)
			}
			load := func(name string, query bool) []float32 {
				f, err := os.Open(filepath.Join(strings.TrimSpace(string(path)), "testdata", name))
				if err != nil {
					t.Fatal(err)
				}
				defer f.Close()
				return encode(Input{Image: f, Query: query})
			}
			var variants [][]float32
			for _, p := range pictures {
				docs = append(docs, load(p.original, false))
				variants = append(variants, load(p.variant, true))
			}
			for lang := range 3 {
				for _, p := range pictures {
					queries = append(queries, encode(Input{Text: p.caption[lang], Query: true}))
				}
			}
			calibrate(t, "scenes", queries, docs, 5)
			calibrate(t, "picture", variants, docs, 50)
		})
	}
}

func calibrate(t *testing.T, name string, queries, docs [][]float32, start int) {
	t.Helper()
	if len(docs) < 2 || len(queries) == 0 || len(queries)%len(docs) != 0 {
		t.Fatal("incomplete calibration set")
	}
	type sample struct {
		score float64
		match bool
	}
	var pairs []sample
	minHit, maxMiss := 1.0, -1.0
	var top, positives int
	for i, query := range queries {
		best, found := -2.0, -1
		for j, doc := range docs {
			score := dot(query, doc)
			if math.IsNaN(score) || math.IsInf(score, 0) {
				t.Fatal("invalid score")
			}
			match := i%len(docs) == j
			// A different photo of the same plush toy is similar for
			// picture search, but only one fits each specific caption.
			if name == "picture" {
				match = pictures[i].subject == pictures[j].subject
			}
			pairs = append(pairs, sample{score, match})
			if match {
				positives++
				minHit = min(minHit, score)
			} else {
				maxMiss = max(maxMiss, score)
			}
			if score > best {
				best, found = score, j
			}
		}
		if found == i%len(docs) {
			top++
		}
	}
	// Prefer the architecture's starting threshold among equally good
	// operating points, to avoid tuning to incidental sample distances.
	var best, base float64
	chosen, tp, fp := start, 0, 0
	for k := 1; k <= 100; k++ {
		yes, no := 0, 0
		for _, p := range pairs {
			if p.score >= float64(k)/100 {
				if p.match {
					yes++
				} else {
					no++
				}
			}
		}
		f1 := float64(2*yes) / float64(positives+yes+no)
		if k == start {
			base = f1
		}
		if f1 > best || f1 == best && math.Abs(float64(k-start)) < math.Abs(float64(chosen-start)) {
			chosen, best, tp, fp = k, f1, yes, no
		}
	}
	t.Logf("%s: %d pairs, top1 %d/%d, min positive %.4f, max negative %.4f, F1@%.2f %.4f, F1@%.2f %.4f (TP %d FP %d FN %d)", name, len(pairs), top, len(queries), minHit, maxMiss, float64(start)/100, base, float64(chosen)/100, best, tp, fp, positives-tp)
	if tp == 0 || top == 0 {
		t.Fatal("no matching examples")
	}
}
