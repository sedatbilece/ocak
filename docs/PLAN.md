# Go Terminal Harness — Detaylı Uygulama Planı

> Tarih: 28.11.2026
> Önceki belge: `Yerel-Model-Harness-Gerekcesi.md` (sorunların ölçümleri ve gerekçe)
> Geçici proje adı: **`ocak`** (komut: `ocak`)

---

## 1. Hedef ve Kapsam

Terminalde çalışan, tek `.exe` olarak dağıtılan bir kodlama ajanı. İki çalışma tarafı var:

| | **Local** | **Cloud** |
|---|---|---|
| Sağlayıcı | Ollama (`http://127.0.0.1:11434`) | OpenRouter (`https://openrouter.ai/api/v1`) |
| Kimlik | Yok | OpenRouter API key |
| Bağlam | 4K – 40K, VRAM'e bağlı | 32K – 1M, modele bağlı |
| Öncelik | Token tasarrufu, VRAM, kararlılık | Kalite, maliyet görünürlüğü |
| Prompt/araç seti | Yalın (~1.5K token) | Tam (~4–6K token) |
| Durum çubuğu | Model, bağlam, GPU, VRAM, tok/s | Model, bağlam, maliyet, kredi, tok/s |

**Kapsam içi:** sohbet + araç kullanan ajan döngüsü, iki sağlayıcı, `/settings` ekranı, canlı durum
göstergeleri, oturum kaydı, izin sistemi.

**Kapsam dışı (ilk sürüm):** LSP entegrasyonu, eklenti sistemi, MCP, çoklu ajan, web arayüzü.
Mimari bunlara kapı bırakacak ama ilk sürümde yapılmayacak.

---

## 2. Teknoloji Seçimleri

| İhtiyaç | Seçim | Neden |
|---|---|---|
| Dil | Go 1.23+ | Tek binary, hızlı açılış, Ollama ile aynı ekosistem |
| TUI çatısı | `github.com/charmbracelet/bubbletea` | Elm mimarisi, olgun, opencode'un eski Go sürümü de bunu kullanıyordu |
| TUI bileşenleri | `charmbracelet/bubbles` | textarea, viewport, list, spinner, progress |
| Stil | `charmbracelet/lipgloss` | Renk, kenarlık, düzen |
| Markdown render | `charmbracelet/glamour` | Model cevaplarını renkli göstermek için |
| Ayar formları | `charmbracelet/huh` | `/settings` içindeki seçim, giriş, onay alanları |
| Config | `github.com/BurntSushi/toml` veya `pelletier/go-toml/v2` | İnsan tarafından okunabilir ayar dosyası |
| API key saklama | `github.com/zalando/go-keyring` | Windows Credential Manager'a yazar, düz metinde tutmaz |
| Token tahmini | `github.com/pkoukk/tiktoken-go` + kalibrasyon | Gönderim öncesi tahmin. Gerçek sayı sağlayıcıdan gelir |
| GPU (NVIDIA) | `nvidia-smi` sorgusu (varsayılan), `github.com/NVIDIA/go-nvml` (opsiyonel) | nvidia-smi her yerde çalışır. NVML daha hızlı ama Windows'ta DLL yükleme gerektirir |
| Diff gösterimi | `github.com/sergi/go-diff` | `edit` aracının önizlemesi |
| Glob/grep | `github.com/bmatcuk/doublestar/v4`, `rg` varsa onu çağır, yoksa Go içi arama | |
| HTTP | Standart `net/http` + kendi ince istemcileri | Ollama modülünü bağımlılık olarak çekmek yerine küçük, kontrol edilebilir istemci |

---

## 3. Mimari

```
┌──────────────────────────────── cmd/ocak ────────────────────────────────┐
│                                                                          │
│  TUI (bubbletea)                                                         │
│  ├─ ChatView      ├─ InputBox     ├─ StatusBar     ├─ SettingsView       │
│  └─ ModelPicker   └─ PermissionDialog              └─ TokenInspector     │
│           │                     ▲                                        │
│           │ tea.Msg             │ olaylar (stream, araç, metrik)         │
│           ▼                     │                                        │
│  Agent (ajan döngüsü) ───────── EventBus ──────── Telemetry              │
│   │   ├─ ContextManager (bütçe, kırpma, özet)        ├─ GPUMonitor       │
│   │   ├─ PromptBuilder  (mod + profil → prompt)      ├─ OllamaPS poller  │
│   │   └─ ToolRunner     (izin + çalıştırma)          └─ CreditPoller     │
│   ▼                                                                      │
│  Provider arayüzü                                                        │
│   ├─ ollama.Provider      → /api/chat, /api/tags, /api/show, /api/ps     │
│   └─ openrouter.Provider  → /chat/completions, /models, /key             │
│                                                                          │
│  Config (TOML)  ·  Keyring  ·  Session store (JSONL)                     │
└──────────────────────────────────────────────────────────────────────────┘
```

### 3.1. Klasör yapısı

```
ocak/
├─ cmd/ocak/main.go              # bayraklar, config yükleme, TUI başlatma
├─ internal/
│  ├─ app/                       # uygulama durumu, EventBus
│  ├─ agent/
│  │  ├─ loop.go                 # mesaj → model → araç → model döngüsü
│  │  ├─ context.go              # bütçe, kırpma, thinking temizleme, compaction
│  │  ├─ prompt.go               # mod ve profile göre system prompt
│  │  └─ toolparse.go            # native tool-call + metin içi yedek parser
│  ├─ provider/
│  │  ├─ provider.go             # ortak arayüz ve tipler
│  │  ├─ ollama/                 # client.go, models.go, vram.go
│  │  └─ openrouter/             # client.go, models.go, credits.go
│  ├─ tools/                     # read, write, edit, bash, grep, glob, ls, webfetch
│  ├─ permission/                # izin kuralları ve onay akışı
│  ├─ telemetry/
│  │  ├─ gpu.go                  # nvidia-smi / NVML
│  │  └─ metrics.go              # tok/s, gecikme, maliyet toplama
│  ├─ config/                    # TOML şeması, varsayılanlar, doğrulama, keyring
│  ├─ session/                   # JSONL oturum kaydı, devam etme
│  └─ tui/
│     ├─ chat.go  input.go  status.go
│     ├─ settings/               # /settings ekranı ve sekmeleri
│     ├─ picker.go               # /model seçici
│     ├─ inspector.go            # /tokens kalem kalem döküm
│     └─ theme.go
├─ prompts/                      # go:embed ile gömülen promptlar
│  ├─ local_build.md   local_plan.md
│  └─ cloud_build.md   cloud_plan.md   compact.md
└─ testdata/                     # sahte sağlayıcı yanıtları, araç testleri
```

### 3.2. Provider arayüzü

İki sağlayıcı da aynı arayüzü uygular. Ajan döngüsü hangisiyle konuştuğunu bilmez.

```go
type Provider interface {
    Name() string                                   // "ollama" | "openrouter"
    ListModels(ctx context.Context) ([]ModelInfo, error)
    ModelDetails(ctx context.Context, id string) (ModelInfo, error)
    Chat(ctx context.Context, req ChatRequest) (<-chan ChatEvent, error) // stream
    Status(ctx context.Context) (ProviderStatus, error) // yüklü model, kredi vb.
}

type ModelInfo struct {
    ID            string
    DisplayName   string
    ContextLength int      // modelin desteklediği max
    MaxOutput     int
    SupportsTools bool
    SupportsThink bool
    SupportsVision bool
    // local
    SizeBytes     int64
    Quantization  string
    Arch          ArchInfo // katman, kv_head, head_dim → VRAM hesabı
    // cloud
    PricePromptPerM     float64 // $ / 1M token
    PriceCompletionPerM float64
}

type ChatRequest struct {
    Model      string
    Messages   []Message
    Tools      []ToolSpec
    MaxTokens  int
    Temperature *float64
    Think      *bool         // local: Ollama "think"; cloud: reasoning ayarı
    NumCtx     int           // yalnızca ollama
    KeepAlive  string        // yalnızca ollama
}

type ChatEvent struct {
    Kind      EventKind      // TextDelta | ThinkingDelta | ToolCall | Usage | Done | Error
    Text      string
    ToolCall  *ToolCall
    Usage     *Usage         // PromptTokens, CompletionTokens, CachedTokens, CostUSD
}
```

### 3.3. Ajan döngüsü

```
kullanıcı mesajı
   │
   ▼
ContextManager.Prepare()  ── bütçeyi aşıyor mu? ──► evet → Compact() → tekrar dene
   │ hayır
   ▼
Provider.Chat(stream) ──► TextDelta → ekrana
   │                  └─► ToolCall  → PermissionCheck → ToolRunner → sonuç kırp → geçmişe ekle
   │                                                                     │
   │◄────────────────────────── tekrar modele (max 25 adım) ◄────────────┘
   ▼
Usage olayı → StatusBar + oturum kaydı
```

- Adım sınırı (varsayılan 25), aynı araç + aynı parametre 3 kez tekrarlanırsa döngü kırılır.
- `Esc` ile anlık iptal: `context.Cancel` stream'i ve çalışan `bash` sürecini durdurur.

---

## 4. Çalışma Tarafları ve Modlar

İki ayrı eksen var: **taraf** (local / cloud) ve **ajan modu** (build / plan).

### 4.1. Taraflar

| Ayar | Local varsayılanı | Cloud varsayılanı |
|---|---|---|
| Prompt profili | `local_*.md` (~600 token) | `cloud_*.md` (~2.500 token) |
| Araç seti | read, write, edit, bash, grep, glob | + ls, webfetch, todo |
| Araç açıklama uzunluğu | Kısa (1–3 cümle) | Uzun (örnekli) |
| Araç çıktı sınırı | 2.000 token | 10.000 token |
| Compaction eşiği | %75 | %85 |
| Thinking | Kapalı (gerekince `/think on`) | Model destekliyorsa "medium" |
| Çıktı payı | 2.048 | 8.192 |
| Durum göstergesi | GPU, VRAM, CPU/GPU oranı | Maliyet, kredi |

Geçiş: `Shift+Tab` (ya da `/side local|cloud`). Ayrıntılar aşağıda (4.3).

### 4.2. Ajan modları

| Mod | Açıklama | Araçlar |
|---|---|---|
| `build` | Varsayılan, dosya düzenler ve komut çalıştırır | Tam set (izinlere tabi) |
| `plan` | Yalnızca okur ve plan yazar | read, grep, glob, ls |
| `bypass` | build gibi, ama hiçbir araç onay sormaz (yasak kuralları geçerli) | Tam set |

Mod değişimi: `Tab` (build → plan → bypass). Modlar config'ten eklenebilir (ör. `review` modu = plan + özel prompt).

### 4.3. Taraf geçişi (local ↔ cloud)

Geçmiş sağlayıcıdan bağımsız bir formatta (`provider.Message`) tutulur. Geçişte bir şey "taşınmaz":
bir sonraki istek aynı geçmişten, yeni hedefin formatına ve bütçesine göre hazırlanır.

**Local → Cloud: her zaman onay sorulur** (geçmiş boşsa sorulmaz, gönderilecek bir şey yoktur).
Local sohbetin sunucuya gitmesi istenmeyebilir.

```
╭──────────────────────────────────────────────────────────────────────╮
│ Switch to CLOUD?                                                     │
│ This local conversation has 12 messages (~9.8K tokens).              │
│ Sending it means it leaves this computer and goes to OpenRouter …    │
│ [s] send history   [n] new cloud conversation (send nothing)  [esc]  │
╰──────────────────────────────────────────────────────────────────────╯
```

| Seçim | Sonuç |
|---|---|
| `s` | Geçmiş bir sonraki istekte olduğu gibi gönderilir (thinking hariç). Aşama 6'da tahmini maliyet de gösterilecek. |
| `n` | Cloud boş bir sohbetle başlar; local geçmiş gönderilmez ve bağlamdan çıkar (ekranda görünmeye devam eder). |
| `esc` | Geçiş iptal, local'de kalınır. |

- Cevap akarken geçiş istenirse önce akış durdurulur.
- Ollama araç çağrılarında olmayan ID'ler OpenAI formatı için geçişte üretilir.

**Cloud → Local: onay sorulmaz** (veri bilgisayardan çıkmaz). Bütçe hesaplanır:
`geçmiş + local prompt + çıktı payı ≤ num_ctx`.

- Sığıyorsa geçmiş olduğu gibi gider; araç çıktıları local sınırına (2.000 token) göre yeniden kırpılır.
- Sığmıyorsa **cloud modeli ayrılmadan önce compact yapar** (local model 16K'ya sığmayan geçmişi okuyamaz):
  eski turların ≤ 400 tokenlık özeti + son 2–4 tur + değişen/açık dosya listesi + aktif görev.
- Geçiş onaylandığı an local model arka planda yüklenmeye başlar.

**Her iki yönde:**
- Hedef tarafta olmayan araçların geçmişteki çağrıları düz metin nota çevrilir
  (ör. local'de `webfetch` yok → `[webfetch: x.com okundu, sonuç: …]`).
- Tokenizer farkı nedeniyle bağlam göstergesi ilk cevapta gerçek sayıyla düzelir.
- Tam geçmiş oturum dosyasında kalır. Compact yalnızca gönderilen isteği küçültür; tekrar cloud'a
  geçildiğinde sığdığı sürece tam geçmiş kullanılır.
- Konuşmaya bir ayraç düşülür: `── switched to CLOUD ──` + ne gönderildiği / özetlendiği.

---

## 5. Local Tarafı: Dezavantajları Önleyen Gereklilikler

Önceki ölçümde opencode'da "merhaba" mesajı 16K bağlamın 14.5K'sını yedi. Local taraf için şu
gereklilikler **zorunlu**:

### L1. Native Ollama API kullanımı
- `/v1` (OpenAI uyumlu) değil, **`/api/chat`** kullanılacak.
- Her istekte `options.num_ctx`, `options.num_predict`, `think`, `keep_alive` gönderilecek.
  Böylece Ollama uygulamasının veya ortam değişkenlerinin ayarı ne olursa olsun bağlam harness'in kontrolünde.

### L2. Prompt bütçesi
- Local system prompt + araç tanımları **≤ 2.000 token** olacak. CI'da test ile kontrol edilir
  (bkz. Bölüm 12).
- Skill, alt ajan, todo, webfetch gibi araçlar local'de varsayılan olarak **kapalı**.
- `~/.claude/skills` gibi dış klasörler otomatik okunmayacak. Ek talimatlar yalnızca proje kökündeki
  `OCAK.md` dosyasından, ve token sayısı gösterilerek eklenecek.

### L3. Bağlamın gerçek ölçümü
- Gösterge, yanıttaki `prompt_eval_count` + `eval_count` ile güncellenecek (tahmin değil).
- Gönderim öncesi tahmin (tiktoken + model başına kalibrasyon katsayısı) ile gerçek sayı arasında
  >%15 fark varsa katsayı güncellenir.
- **Kırpılma tespiti:** tahmin > `num_ctx` ama `prompt_eval_count` ≈ `num_ctx` ise Ollama kırpmıştır →
  kırmızı uyarı: "Bağlam aşıldı, eski mesajlar modele ulaşmadı".

### L4. Bağlam koruma
- **Araç çıktısı kırpma:** her sonuç en fazla 2.000 token. Kesilen kısım için not:
  `[kırpıldı: 840 satırın 1–120'si gösterildi, devamı için read offset=120]`.
- **`read` aracı** varsayılan olarak 200 satır okur, büyük dosyada satır aralığı ister.
- **Thinking temizleme:** önceki turların thinking içeriği geçmişe gönderilmez.
- **Compaction:** %75'te eski turlar modelin kendisine ≤ 400 tokenlık bir özete dönüştürtülür.
  Son 4 tur, açık dosya listesi ve aktif görev olduğu gibi kalır.
- **Çıktı payı rezervi:** `num_ctx − num_predict − güvenlik payı (512)` hiçbir zaman aşılmaz.

### L5. VRAM farkındalığı
- Model seçilirken `/api/show` ile mimari okunur, KV önbellek boyutu hesaplanır:

  ```
  KV (bayt) = 2 × katman × kv_head × head_dim × num_ctx × eleman_boyutu
  eleman_boyutu: f16 = 2, q8_0 ≈ 1.06, q4_0 ≈ 0.56
  Gerekli VRAM ≈ model ağırlıkları + KV + ~0.5 GB sabit yük
  ```

- `/settings` içinde `num_ctx` değiştirilirken tahmini VRAM canlı gösterilir. Kart kapasitesini aşacaksa
  sarı/kırmızı uyarı verilir.
- Model yüklendikten sonra `/api/ps` ile `size_vram < size` kontrol edilir. Model kısmen CPU'daysa
  durum çubuğunda **`GPU %82 / CPU %18`** gibi kırmızı gösterilir ve öneri sunulur
  ("num_ctx 12K'ya düşürülsün mü?").

### L6. Tool-calling güvenilirliği
- Model `tools` yeteneği yoksa (`/api/show` → `capabilities`) araçlar JSON-in-text moduna geçer.
- **Yedek parser:** native çağrı yoksa metindeki `<tool_call>{...}</tool_call>` veya kod bloğu içi JSON yakalanır.
- **Öğretici hata mesajları:** yanlış parametrede tek satırlık doğru örnek döner:
  `edit: 'old' bulunamadı. Önce read ile dosyayı oku, birebir aynı metni ver.`
- **Doğrulama:** `edit` sonrası dosya tekrar okunup değişikliğin uygulandığı kontrol edilir.

### L7. Sunucu ayarlarının denetimi
- Açılışta Ollama sürümü ve `OLLAMA_FLASH_ATTENTION`, `OLLAMA_KV_CACHE_TYPE` değerleri
  (log veya ortamdan) okunur. Önerilen ayarlardan farklıysa `/doctor` komutu uyarır ve
  nasıl ayarlanacağını gösterir. Harness bu sunucu ayarlarını kendisi değiştirmez.
- `keep_alive` profilden gelir (varsayılan 30 dk). Uygulama kapanırken "modeli bellekten boşalt"
  seçeneği (`keep_alive: 0`).

### L8. Model profilleri
- Yeni model ilk seçildiğinde otomatik profil oluşturulur: desteklenen max bağlam, VRAM'e sığan önerilen
  `num_ctx`, yeteneklerden araç modu ve thinking.
- Kullanıcı `/settings → Model profilleri` ekranından değiştirir.

---

## 6. Cloud Tarafı (OpenRouter)

### C1. Kimlik ve güvenlik
- API key `/settings → Cloud → API key` ekranından girilir, **Windows Credential Manager'a**
  (`go-keyring`) yazılır. Config dosyasında düz metin olarak tutulmaz.
- Öncelik sırası: `OPENROUTER_API_KEY` ortam değişkeni → keyring.
- Ekranda yalnızca son 4 hanesi gösterilir. Loglara ve oturum kayıtlarına key yazılmaz.

### C2. Model kataloğu
- `GET /api/v1/models` ile liste alınır, 24 saat önbelleğe yazılır.
- Kullanılan alanlar: `context_length`, `pricing.prompt`, `pricing.completion`, `supported_parameters`
  (araç ve reasoning desteği için), `top_provider.max_completion_tokens`.
- `/model` seçicide arama, filtreler (araç destekli, ücretsiz, bağlam ≥ X) ve fiyat sütunu.
- Favoriler config'te tutulur.

### C3. Kullanım ve maliyet
- Her yanıttaki `usage` alanından prompt/completion/cached token ve maliyet okunur.
- Oturum toplam maliyeti ve son istek maliyeti durum çubuğunda gösterilir.
- `GET /api/v1/key` ile kalan kredi ve limit 60 sn'de bir (ve her istekten sonra) sorgulanır.
- **Bütçe koruması:** config'te oturum başına üst sınır (`max_session_usd`). Aşılınca ajan durur ve onay ister.

### C4. Dayanıklılık
- 429/5xx için üstel geri çekilme (3 deneme).
- Opsiyonel yedek model listesi (OpenRouter'ın `models` dizisiyle fallback).
- Prompt caching destekleyen modellerde system prompt ve araç tanımları sabit sırada tutularak
  önbellek isabeti artırılır. İsabet `CachedTokens` olarak gösterilir.

---

## 7. Arayüz (TUI)

Genel düzen opencode / Claude Code benzeri: üstte sohbet, altta giriş kutusu, en altta durum çubuğu.

### 7.1. Ana ekran — Local

```
┌ ocak ─ ~/projeler/api ──────────────────────────────────── build ─┐
│                                                                   │
│ › auth.go'daki token süresini 1 saate çıkar                       │
│                                                                   │
│ ● read  internal/auth/auth.go (1-120)                       ✓ 0.1s│
│ ● edit  internal/auth/auth.go                               ✓     │
│   │ - TokenTTL = 15 * time.Minute                                 │
│   │ + TokenTTL = 1 * time.Hour                                    │
│                                                                   │
│ Token süresi 1 saate çıkarıldı.                                   │
│                                                                   │
├───────────────────────────────────────────────────────────────────┤
│ > _                                                               │
├───────────────────────────────────────────────────────────────────┤
│ LOCAL · qwen3-abliterated:8b · ●yüklü 28dk │ ctx ███████░░░ 7.2K/16K 45% │
│ GPU 4060Ti ▕██████▏ 94% · VRAM 6.9/8.0 GB · 61°C · 100% GPU │ 38 tok/s │
└───────────────────────────────────────────────────────────────────┘
```

### 7.2. Ana ekran — Cloud (durum çubuğu)

```
│ CLOUD · anthropic/claude-sonnet-5.5 · ●hazır │ ctx ██░░░░░░░░ 41K/200K 20% │
│ istek $0.012 · oturum $0.384 · kredi $18.62 · cache %72          │ 92 tok/s │
```

### 7.3. Durum alanları ve kaynakları

| Alan | Local kaynağı | Cloud kaynağı | Yenileme |
|---|---|---|---|
| Model adı | config / seçim | config / seçim | anlık |
| Model durumu | `/api/ps`: yüklü/yükleniyor/boşaltıldı, kalan keep_alive | Son istek sonucu: hazır / hız sınırı / hata | 5 sn |
| Bağlam | `prompt_eval_count + eval_count` / `num_ctx` | `usage.prompt_tokens + completion` / `context_length` | her yanıt |
| Bağlam rengi | yeşil < %60, sarı < %75, kırmızı ≥ %75 | aynı | |
| GPU kullanımı | `nvidia-smi utilization.gpu` | — | 2 sn (yalnızca stream sırasında 1 sn) |
| VRAM | `memory.used/memory.total` | — | 2 sn |
| GPU sıcaklık/güç | `temperature.gpu`, `power.draw` | — | 2 sn |
| GPU/CPU oranı | `/api/ps` `size_vram / size` | — | model yüklenince |
| Hız | `eval_count / eval_duration` | completion token / süre | her yanıt |
| Maliyet / kredi | — | `usage.cost`, `/api/v1/key` | her yanıt / 60 sn |

GPU sorgu komutu:
```
nvidia-smi --query-gpu=name,utilization.gpu,memory.used,memory.total,temperature.gpu,power.draw --format=csv,noheader,nounits -l 2
```
Tek bir uzun ömürlü süreç (`-l 2`) çalıştırılır, her 2 sn'de bir satır okunur (her seferinde yeni süreç açmaktan ucuz).
NVIDIA dışı kartlarda GPU alanı "bilinmiyor" gösterilir; VRAM bilgisi yine `/api/ps`'ten gelir.

### 7.4. Diğer ekranlar

- **`/model` seçici:** sol sütunda taraf (Local/Cloud), sağda liste. Local'de boyut, quantization,
  max bağlam, tahmini VRAM; Cloud'da bağlam, $/1M giriş-çıkış, araç desteği.
- **`/tokens` (TokenInspector):** son isteğin kalem kalem dökümü — system prompt, her araç tanımı,
  geçmiş, araç çıktıları. (opencode'da elle proxy ile yaptığımız ölçümün dahili hali.)
- **İzin diyaloğu:** `bash`/`write` için `[e] evet  [h] hayır  [o] bu oturumda hep  [d] düzenle`.
- **`/doctor`:** Ollama erişimi, sürüm, flash attention/KV ayarı, GPU sürücüsü, API key geçerliliği.

### 7.5. Kısayollar

| Tuş | İşlev |
|---|---|
| `Enter` / `Shift+Enter` | Gönder / yeni satır |
| `Tab` | build ↔ plan |
| `Shift+Tab` | Local ↔ Cloud |
| `Esc` | Akışı / aracı iptal et |
| `Ctrl+P` | Komut paleti |
| `Ctrl+M` | Model seçici |
| `Ctrl+T` | Thinking bölümlerini aç/kapat |
| `Ctrl+L` | Ekranı temizle (oturum korunur) |

---

## 8. Ayarlar: `/settings`

### 8.1. Ekran

```
┌ Ayarlar ───────────────────────────────────────────────────────────┐
│ ▸ Genel        │  Local (Ollama)                                   │
│   Local        │                                                   │
│   Cloud        │  Sunucu adresi     http://127.0.0.1:11434   ✓ v0.20.6│
│   Modeller     │  Varsayılan model  huihui_ai/qwen3-abliterated:8b ▾│
│   Araçlar      │  Bağlam (num_ctx)  ◂ 16384 ▸                       │
│   İzinler      │     tahmini VRAM: 5.0 + 1.2 KV + 0.5 = 6.7 / 8.0 GB ✓│
│   Görünüm      │  Çıktı payı        2048                            │
│                │  Thinking          ○ açık  ● kapalı                │
│                │  keep_alive        30m                             │
│                │  Araç çıktı sınırı 2000 token                      │
│                │  Compaction eşiği  %75                             │
│                │  GPU izleme        ● nvidia-smi ○ NVML ○ kapalı    │
│                │                                                   │
│                │  [Kaydet]  [Varsayılana dön]  [İptal]             │
└────────────────────────────────────────────────────────────────────┘
 ↑↓ gezin · ←→ değer · Enter düzenle · Ctrl+S kaydet · Esc çık
```

### 8.2. Sekmeler

| Sekme | Ayarlar |
|---|---|
| Genel | Varsayılan taraf, varsayılan mod, dil (tr/en), oturum kayıt klasörü |
| Local | Sunucu adresi, model, num_ctx, çıktı payı, thinking, keep_alive, kırpma, compaction, GPU izleme |
| Cloud | API key (maskeli), model, çıktı payı, reasoning düzeyi, oturum bütçesi, yedek modeller, kredi uyarı eşiği |
| Modeller | Model başına profil listesi; seçilen modelin profilini düzenleme |
| Araçlar | Taraf başına açık araçlar, `bash` zaman aşımı, yasaklı komutlar |
| İzinler | Araç başına: sor / izin ver / yasakla; çalışma klasörü dışına yazma |
| Görünüm | Tema, markdown render, thinking gösterimi, durum çubuğu alanları |

### 8.3. Kurallar

- Değişiklikler **anında doğrulanır** (adres erişilebilir mi, key geçerli mi, VRAM yetiyor mu).
- Kaydedilen ayar bir sonraki istekten itibaren geçerli; `num_ctx` değişirse model yeniden yüklenir ve
  kullanıcıya bildirilir.
- Komut satırından da değiştirilebilir: `/set local.num_ctx 24576`, `/set cloud.model openai/gpt-5`.
- Proje bazlı geçersiz kılma: proje kökünde `.ocak/config.toml` (yalnızca izin verilen alanlar).

### 8.4. Config dosyası

Konum: `%APPDATA%\ocak\config.toml`

```toml
[general]
side = "local"            # local | cloud
mode = "build"            # build | plan
language = "tr"

[local]
host = "http://127.0.0.1:11434"
model = "qwen35-coder:latest"
num_ctx = 16384
num_predict = 2048
think = false
keep_alive = "30m"
tool_output_limit = 2000
compact_at = 0.75
gpu_monitor = "nvidia-smi"   # nvidia-smi | nvml | off
tools = ["read", "write", "edit", "bash", "grep", "glob"]
tool_mode = "auto"           # auto: araç desteği varsa native

[cloud]
provider = "openrouter"
model = "anthropic/claude-sonnet-5.5"
max_tokens = 8192
reasoning = "medium"
max_session_usd = 2.00
fallback_models = []
tools = ["read", "write", "edit", "bash", "grep", "glob", "ls", "webfetch", "todo"]
# API key burada DEĞİL: keyring veya OPENROUTER_API_KEY

[permissions]
bash = "ask"              # ask | allow | deny
write = "ask"
edit = "ask"
outside_workdir = "deny"
bash_deny = ["rm -rf /", "format", "del /s"]

[models."qwen35-coder:latest"]
num_ctx = 49152
tool_mode = "native"     # auto | native | text (model başına)

[models."huihui_ai/qwen3-abliterated:8b"]
tool_mode = "text"
```

---

## 9. Araçlar

| Araç | Local açıklama (token) | Davranış |
|---|---:|---|
| `read` | ~80 | Satır aralığı, varsayılan 200 satır, satır numaralı çıktı |
| `write` | ~60 | Yeni dosya; var olan dosyada önce `read` zorunlu |
| `edit` | ~110 | Birebir eşleşen metni değiştirir; benzersiz değilse hata + ipucu; diff önizleme |
| `bash` | ~120 | Windows'ta PowerShell, zaman aşımı 120 sn, çıktı kırpma, izin |
| `grep` | ~70 | `rg` varsa onu kullanır, sonuç sayısı sınırı |
| `glob` | ~50 | `doublestar` desenleri, `.gitignore` saygılı |
| `ls` | ~40 | (cloud) ağaç görünümü, derinlik sınırı |
| `webfetch` | ~60 | (cloud) sayfayı markdown'a çevirir, boyut sınırı |
| `todo` | ~90 | (cloud) görev listesi |

Hedef: local araç tanımlarının toplamı **≤ 600 token**.

---

## 10. Oturum ve Güvenlik

- Oturumlar `%APPDATA%\ocak\sessions\<tarih>-<id>.jsonl` (her mesaj ve araç çağrısı bir satır).
- `ocak --continue` son oturumdan, `ocak --resume` listeden devam.
- `bash` çalışma klasöründe başlar, ortam değişkenlerinden `*_KEY`, `*_TOKEN` ile bitenler süzülür.
- Çalışma klasörü dışına yazma varsayılan olarak yasak.
- Cloud tarafında dosya içerikleri dışarı gönderilir; ilk cloud kullanımında bir kez bilgi notu gösterilir.

---

## 11. Yol Haritası

| Aşama | Süre (tahmini) | İçerik | Bitti sayılma ölçütü |
|---|---|---|---|
| **0. İskelet** | 2–3 gün | Proje yapısı, config yükleme, bubbletea iskeleti, sahte provider | `ocak` açılıyor, sahte cevap stream ediliyor |
| **1. Local çekirdek** | 4–5 gün | Ollama istemcisi, model keşfi, `num_ctx` gönderimi, bağlam göstergesi | "merhaba" ≤ 2.000 token; gösterge `prompt_eval_count` ile birebir |
| **2. Araçlar + izin** | 5–7 gün | 6 temel araç, izin diyaloğu, çıktı kırpma, yedek parser | 8B model, 10 basit düzenleme görevinin ≥ 8'ini tamamlıyor |
| **3. Bağlam yönetimi** | 3–4 gün | Thinking temizleme, compaction, kırpılma tespiti, `/tokens` | 30+ turluk oturum bağlam aşımı olmadan sürüyor |
| **4. GPU + durum** | 2–3 gün | nvidia-smi izleyici, `/api/ps` poller, VRAM hesabı ve uyarıları | Durum çubuğu 2 sn'de bir güncel; CPU'ya taşma uyarısı tetikleniyor |
| **5. `/settings`** | 4–5 gün | Sekmeli ayar ekranı, canlı doğrulama, `/set`, profiller | Tüm config alanları terminalden değiştirilebiliyor |
| **5b. Yeni araçlar** | 3–5 gün | `todo`, `multiedit`, `ls`, `symbols`, düzenleme sonrası kontrol, arka planda `bash` (docs/ARAC-ADAYLARI.md) | Eval ve 32 turluk test yeni araçlarla geçiyor; prompt + araçlar ≤ 2.000 token |
| **6. Cloud** | 4–5 gün | OpenRouter istemcisi, keyring, katalog, maliyet/kredi, bütçe | Local ↔ cloud geçişi oturumu bozmadan çalışıyor |
| **7. Cila** | 3–4 gün | `/doctor`, oturum devam, tema, Windows/Linux/macOS build | Tek `.exe` temiz bir Windows'ta çalışıyor |

Toplam: tek geliştiriciyle yaklaşık **5–7 hafta**.

### 11.1. Aşama 7 yapılacaklar (kullanıcı notları, 29.11.2026)

| No | Konu | Not |
|---|---|---|
| 7.1 | Değişiklik sonrası bütünlük kontrolü (**yapıldı 30.11.2026**, bkz. KARARLAR) | Bir dosya değiştirildiğinde yalnız ilgili kısmın değiştiği, dosyanın geri kalanının bozulmadığı kontrol edilmeli. Örnek olay: README başlığına ✨ ekleme testinde dosya 10 satıra kesildi, başına BOM eklendi, satır sonları CRLF oldu (büyük olasılıkla `bash` üzerinden PowerShell `Get-Content -TotalCount 10 … \| Set-Content`; `edit` aracı değil). `bash` ile yapılan dosya yazımları da kapsanmalı. |
| 7.2 | Arayüzde git diff görünümü (**yapıldı 30.11.2026**) | Değişiklik yapıldığında sohbette git diff tarzında silinen satırlar kırmızı, eklenenler yeşil gösterilmeli. Şu an diff yalnız onay penceresinde (en fazla 14 satır); bypass modunda ve `[a]` sonrasında hiç görünmüyor. |
| 7.3 | System prompt'ta ortam bilgisi (**yapıldı 30.11.2026**, bkz. PROMPT-ANALIZ.md) | Çalışma dizini ve temel bilgiler (işletim sistemi, kabuk, tarih, git durumu …) system prompt'a verilebilir. Diğer harness'ların (opencode, pi, Claude Code …) bunu ne düzeyde yaptığına bakılmalı. Prompt bütçesi (≤ 2.000 token) ve KV önbelleği için prompt'un oturum boyunca sabit kalması gözetilmeli. |
| 7.4 | Tema ve renkler (**yapıldı 11.12.2026**, bkz. KARARLAR) | Mevcut renk tonları, tema ve yazı stilleri çıkarılıp analiz edilecek; uyumlu birkaç arayüz denenip aralarından seçim yapılacak. |
| 7.5 | Ctrl+C ile kapanmama (**yapıldı 30.11.2026**) | Çıkış `/exit` (`/quit`) ile yapılabildiğinden Ctrl+C'nin uygulamayı kapatması engellenebilir (ör. yalnız cevabı durdursun ya da ikinci basışta çıksın). |

---

## 12. Test Stratejisi

- **Birim testleri:** context bütçesi, kırpma, compaction seçimi, VRAM hesabı, tool parser.
- **Prompt bütçe testi:** local prompt + araç tanımlarının token sayısı 2.000'i geçerse test başarısız olur.
- **Sahte sağlayıcı:** `testdata/` içindeki kayıtlı yanıtlarla ajan döngüsü ağsız test edilir.
- **Gerçek model değerlendirmesi:** 20 küçük görevlik set (dosya düzenle, hata bul, test ekle) her
  modelde koşulur; başarı oranı, ortalama token, süre tablosu üretilir (`ocak eval`).
- **TUI:** `teatest` ile ekran görüntüsü (golden) testleri.

---

## 13. Riskler

| Risk | Etki | Önlem |
|---|---|---|
| 8B modellerin tool-calling'i güvenilmez | Görevler yarıda kalır | Yedek parser, öğretici hatalar, `eval` setiyle model seçimi |
| nvidia-smi her sistemde yok / yavaş | GPU alanı boş | NVML seçeneği, yoksa yalnızca `/api/ps` verisi |
| Ollama API değişiklikleri | İstemci bozulur | İnce istemci + sürüm kontrolü + entegrasyon testi |
| OpenRouter alan adlarının değişmesi | Maliyet/kredi yanlış | Alanlar opsiyonel okunur, eksikse "—" gösterilir |
| Kapsam büyümesi (LSP, MCP, eklenti) | Süre uzar | İlk sürüm kapsamı Bölüm 1'de sabit |
