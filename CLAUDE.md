# ocak — geliştirme notları

Terminal kodlama ajanı; yerel (Ollama) ve bulut (OpenRouter) modeller. Go, tek `.exe`.
Tanıtım için [README.md](README.md), alınan her kararın gerekçesi ve ölçümü için [docs/KARARLAR.md](docs/KARARLAR.md).

## Kurallar

- **Dil:** kod, yorumlar, arayüz metinleri, model prompt'ları (`prompts/*.md`) ve commit mesajları **İngilizce**.
  Planlama belgeleri (`docs/`, bu dosya, README) **Türkçe**.
- **Platform:** önce Windows / Windows Terminal; kod çapraz platform yazılır. Varsayılan kabuk PowerShell 5.1.
- **CI yok:** testler yerelde koşar. Commit öncesi `go test ./...` ve `go vet ./...` temiz olmalı.
- **Karar kaydı:** davranışı değiştiren her karar `docs/KARARLAR.md` tablosuna tarih, konu ve gerekçeyle eklenir;
  ölçüm yapıldıysa sonuç sayılarıyla yazılır. Aşama bitince `docs/PLAN.md` yol haritası ve README "Durum" güncellenir.
- **Commit:** aşama başına bir commit, başlık `Stage N: ...` biçiminde.

## Derleme ve çalıştırma

```powershell
go build -ldflags "-X main.version=0.0.8-stage7" -o bin\ocak.exe .\cmd\ocak
.\bin\ocak.exe -init-config   # %APPDATA%\ocak\config.toml
.\bin\ocak.exe -config .\dev.local.toml -side local
go test ./...
```

`general.provider = "fake"` iki tarafta da sahte sağlayıcıyı kullanır (Ollama gerekmez). `bin/`, `*.exe`,
`.ocak/`, `*.local.toml` git dışıdır.

## Kod haritası

| Yol | İçerik |
|---|---|
| `cmd/ocak/main.go` | Bayraklar, config yükleme, TUI başlatma; `main.version` ldflags ile |
| `internal/agent/` | `loop.go` ajan döngüsü (25 adım, tekrar koruması, hatırlatma/nudge), `context.go` bütçe + compaction + token tahmini, `toolparse.go` text modu ve XML (`<function=…>`) parser |
| `internal/tools/` | Araçlar. `tools.go` kayıt ve açıklamalar, `fuzzy.go` esnek `edit` eşleşmesi (`replaceIn`, `multiedit` de kullanır), `check.go` düzenleme sonrası kontrol, `jobs.go` arka plan `bash`, `encoding.go` UTF-16/BOM, `leftover.go` yarım yeniden adlandırma uyarısı, `integrity.go` `bash` sonrası dosya biçimi geri yükleme ve satır sayısı bildirimi, `pschain.go` PowerShell 5.1 için `&&`/`||` çevirisi, `pdf.go` + `pdf_browser.go` Markdown/HTML → PDF (Edge/Chrome headless; varsayılan listelerde yok), `progress.go` çalışan aracın canlı çıktısı (`WithProgress`) |
| `internal/permission/` | İzin kuralları; `readonly.go` onaysız salt-okur `bash` tespiti |
| `internal/provider/` | Ortak arayüz (`provider.go`), `ollama/` native API istemcisi + VRAM, `openrouter/` OpenAI uyumlu SSE istemcisi (araç çağrısı birleştirme, ID yeniden numaralama, `cache_control`, katalog önbelleği, kredi), `fake/` sahte sağlayıcı |
| `internal/secret/` | OpenRouter key'i: Windows DPAPI ile şifreli `openrouter.key` (config'in yanında); `/key` yazar |
| `internal/telemetry/` | `nvidia-smi -lms` ile GPU izleme |
| `internal/config/` | TOML şeması ve varsayılanlar; `fields.go` = `/settings`, `/set`, `/get`'in tek alan tablosu |
| `internal/tui/` | bubbletea arayüzü: sohbet, durum çubuğu, `/model` seçici + profil paneli, `/settings`, `/tokens`, taraf geçişi; `render_tool.go` araç blokları, canlı çıktı, düşünme, Ctrl+O açık görünüm, çıkışta konuşma dökümü; `themes.go` hazır paletler, `styles.go` `applyUI` ile `[ui]`'dan stil üretimi ve arka plan boyama, `prefs.go` `/preferences` görünüm önizlemesi |
| `prompts/` | `go:embed` ile gömülen system prompt'lar (`local_*.md`, `cloud_*.md`); `Render` yer tutucuları doldurur, sondaki `<env>` bloğu (OS, kabuk, tarih, dizin, git) oturum boyunca sabit |

## Değişmez sınırlar (testlerle korunuyor)

- **Prompt bütçesi:** "merhaba" + system prompt + araç tanımları ≤ **2.000 token** (son Ollama ölçümü 1.680, qwen35-coder, 02.12.2026).
- **Araç açıklamaları:** `TestLocalToolDescriptionsBudget` toplam ≤ **600** (şu an ~594). Yeni araç eklemek
  için önce mevcut açıklamalardan yer açmak gerekir; prompt'ta zaten yazan talimatı açıklamada tekrarlama.
- **Config ↔ alan tablosu:** config dosyasındaki her anahtarın `config.Fields`'ta bir alanı olmalı (test denetler).
  Yeni ayar = struct alanı + varsayılan + `Fields` girdisi.
- **KV önbelleği:** system prompt oturum boyunca sabit kalmalı; değişen durum (ör. `todo` listesi) prompt'a değil
  mesajlara eklenir, yoksa Ollama önbelleği boşa gider.

## Model ve Ollama ile ilgili bilinmesi gerekenler

- Ana geliştirme modeli `qwen35-coder:latest` (Qwen3.5 9B, Q4_K_M, 48K bağlam, %100 GPU, Ollama 0.40.19).
  Araç çağrı modu **native** olmalı: Ollama'nın yerleşik qwen3.5 parser'ı text modunu bozuyor.
  qwen3 8B ise **text** modunda daha iyi (native'de tab içeren JSON sessizce atılıyor).
- `think` yalnızca `thinking` yeteneği olan modellere gönderilir; `num_ctx` modelin azamisini aşamaz.
- Ollama'da tokenize endpoint'i yok: tahmin karakter × katsayı, gerçek sayı (`prompt_eval_count`) ile kalibre edilir.
- Küçük modeller JSON argümanlarına ham tab/satır sonu koyar; parser'lar bunu onarmalı, reddetmemeli.
- Sonuçlar koşudan koşuya değişir: model davranışına dair bir sonuç için birden çok tekrar (`OCAK_EVAL_RUNS`) gerekir.

## Gerçek modelle testler

Hepsi ortam değişkeni verilmezse atlanır; açık bir Ollama sunucusu ister ve uzun sürer.
Başka bir oturumda koşuyorsa aynı modeli paralel yükleyip ölçümleri bozma.

```powershell
# Ollama istemcisi entegrasyonu
$env:OCAK_OLLAMA_MODEL = "qwen35-coder:latest"; go test ./internal/provider/ollama -run Real -v
```

```powershell
# Düzenleme değerlendirmesi: 10 görev (Aşama 2 ölçütü ≥ 8/10)
$env:OCAK_OLLAMA_MODEL = "qwen35-coder:latest"; $env:OCAK_EVAL_NUM_CTX = "49152"; $env:OCAK_EVAL_RUNS = "3"; go test ./internal/agent -run Eval -v -timeout 60m
```

```powershell
# 32 turluk oturum: bağlam aşımı ve hafıza (Aşama 3 ölçütü)
$env:OCAK_OLLAMA_MODEL = "qwen35-coder:latest"; go test ./internal/agent -run Session -v -timeout 60m
```

```powershell
# Canlı durum çubuğu ve CPU'ya taşma uyarısı (gerçek GPU)
$env:OCAK_LIVE = "1"; go test ./internal/tui -run Live -v -timeout 10m
```

| Değişken | Anlamı |
|---|---|
| `OCAK_OLLAMA_MODEL` | Model adı (gerçek testleri açar) |
| `OCAK_OLLAMA_HOST` | Sunucu, varsayılan `http://127.0.0.1:11434` |
| `OCAK_EVAL_TOOL_MODE` | `auto` / `native` / `text` |
| `OCAK_EVAL_RUNS` | Tekrar sayısı (varsayılan 1) |
| `OCAK_EVAL_ONLY` | Yalnız bu adlı görev |
| `OCAK_EVAL_NUM_CTX` | Eval'de `num_ctx` (varsayılan 16384) |
| `OCAK_SESSION_NUM_CTX` | Oturum testinde `num_ctx` (varsayılan 8192) |
| `OCAK_EVAL_TOOLS` | Araç seti (varsayılan yerel varsayılan set; eski 6'lı set için) |
| `OCAK_EVAL_VERBOSE` | Başarısız çağrıların argümanlarını ve özetleri yazdır |
| `OCAK_EVAL_CLOUD_MODEL` | OpenRouter modeli (eval, oturum ve uzun todo testi; kredi harcar) |
| `OCAK_EVAL_PROFILE` | `local`: bulut modelini yerel prompt, araç ve bağlam ayarlarıyla koştur (Ollama yokken `qwen/qwen3.5-9b` = qwen35-coder vekili) |
| `OCAK_EVAL_PROMPT` | System prompt şablonu dosyası (`internal/agent/testdata/prompts/`, A = Aşama 6 prompt'u) |
| `OCAK_EVAL_SET` | `base` (Aşama 2'nin 10 görevi), `hard` (ortama bağlı 6 görev) ya da `all` |
| `OCAK_EVAL_KEEP` | Her görevin başlangıç (`before/`) ve bitiş (`after/`) dosyalarını bu klasöre kopyalar |
| `OCAK_PDF_REAL` | `pdf` aracını gerçek Edge/Chrome ile dener (`go test ./internal/tools -run RealPDF`); PDF eval'i: `-run TestEvalPDF` |
| `OCAK_LIVE`, `OCAK_SPILL_MODEL` | Canlı TUI testi ve taşma testinde kullanılacak model |

## Bulut (OpenRouter) ile ilgili bilinmesi gerekenler

- Key önceliği: `OPENROUTER_API_KEY` → `/key` ile kaydedilen şifreli dosya. Key config'e, loglara, ekrana yazılmaz
  (yalnız son 4 hane).
- `cache_control` yalnız `anthropic/` ve `google/gemini` modellerine eklenir (system prompt + son kullanıcı/araç
  mesajı); diğerleri kendiliğinden önbellekler. Haiku 5.5'te ikinci istek 6.411/6.415 token önbellekten, ~12 kat ucuz.
- Yönlendirici modeller (`openrouter/auto`) fiyatı `-1` bildirir: `PriceVaries`, "free" değildir.
- Gerçek API testleri (kredi harcar, sentin altında):

```powershell
$env:OCAK_OPENROUTER_REAL = "1"; go test ./internal/provider/openrouter -run Real -v
$env:OCAK_LIVE_CLOUD = "1"; go test ./internal/tui -run LiveCloud -v
$env:OCAK_EVAL_CLOUD_MODEL = "deepseek/deepseek-v4-flash"; go test ./internal/agent -run Eval -v
# Ollama yokken yerel tarafı ölçmek (qwen35-coder vekili), prompt dosyasıyla:
$env:OCAK_EVAL_CLOUD_MODEL = "qwen/qwen3.5-9b"; $env:OCAK_EVAL_PROFILE = "local"; $env:OCAK_EVAL_SET = "all"; $env:OCAK_EVAL_RUNS = "3"; go test ./internal/agent -run TestEvalEditTasks -v -timeout 60m
```

## Açık konular

Güncel liste `docs/KARARLAR.md` → "Açık konular (5b, güncel)" ve Aşama 6–7 satırları. Özetle: qwen35-coder `todo`'yu
kullanmıyor, küçük bağlamda "hepsini oku, sonra düzenle" yeniden okuma döngüsüne giriyor, Ollama qwen3.5 parser
hatasının sıklığı ölçülmedi. 7.3 prompt'ları yerel `qwen35-coder` ile de doğrulandı (32K 15,7/16, 48K 16,0/16; eski prompt 15,0). Bulut prompt'u (CD) ölçülmedi. Prompt değişikliği yapmadan önce
`docs/PROMPT-ANALIZ.md`'yi oku: yeni kural ancak ölçülmüş bir hataya karşılık gelirse eklenir; karar zayıf modelle
(qwen3.5-9b, DeepSeek-flash) verilir, Luna tavanda. Aşama 7'de kalan: 7.4 tema, `/doctor`, oturuma devam, build.
Araştırılmış ama uygulanmamış iyileştirmeler (edit ipucu, tekrar uyarısı, örnekleme ayarları, aday modeller):
[docs/IYILESTIRME-ONERILERI.md](docs/IYILESTIRME-ONERILERI.md).
