# ocak

Terminal üzerinde çalışan, yerel (Ollama) ve bulut (OpenRouter) modellerle kullanılan bir kodlama ajanı.
Go ile yazılır, tek `.exe` olarak dağıtılır.

> Durum: **Aşama 5 (`/settings`)**. Tüm ayarlar `/settings` ekranından ya da `/set anahtar değer` ile değiştirilir ve config'e kaydedilir.
> Aşama 4: Durum çubuğunda canlı GPU/VRAM/sıcaklık, modelin GPU payı ve CPU'ya taşma uyarısı; `/model` panelinde tahmini VRAM.
> Aşama 3: Uzun oturumlarda eski araç çıktıları kısaltılır, eski turlar özetlenir; `/tokens` son isteğin token dökümünü gösterir.
> Local taraf Ollama'ya native API ile bağlanıyor ve ajan
> `read`, `grep`, `glob`, `edit`, `write`, `bash` araçlarını kullanıyor. `edit`, `write` ve `bash` önce
> izin ister. Cloud taraf Aşama 6'ya kadar sahte sağlayıcıyı kullanıyor.

## Derleme ve çalıştırma

Go 1.27+ gerekir (`go.mod` ile aynı).

```powershell
go build -ldflags "-X main.version=0.0.6-stage5" -o bin\ocak.exe .\cmd\ocak
.\bin\ocak.exe                # arayüzü açar
.\bin\ocak.exe -init-config   # %APPDATA%\ocak\config.toml dosyasını varsayılanlarla oluşturur
.\bin\ocak.exe -version
go test ./...
```

Gerçek Ollama ile entegrasyon testi (sunucu açık olmalı):

```powershell
$env:OCAK_OLLAMA_MODEL = "qwen35-coder:latest"; go test ./internal/provider/ollama -run Real -v
```

Canlı durum testi (gerçek GPU ve Ollama; qwen3 8B'yi 32K bağlamla yükleyip CPU'ya taşma uyarısını dener):

```powershell
$env:OCAK_LIVE = "1"; go test ./internal/tui -run Live -v -timeout 10m
```

Düzenleme değerlendirmesi (10 küçük görev, Aşama 2 ölçütü ≥ 8/10; birkaç dakika sürer):

```powershell
$env:OCAK_OLLAMA_MODEL = "qwen35-coder:latest"; $env:OCAK_EVAL_NUM_CTX = "49152"; $env:OCAK_EVAL_RUNS = "3"; go test ./internal/agent -run Eval -v -timeout 60m
```

Ana model `qwen35-coder:latest` (Qwen3.5 9B, 48K bağlam, native araç çağrısı; değerlendirmede 10/10).
Araç çağrı modu model başına ayarlanır (`[models."<ad>"].tool_mode = auto | native | text`): bazı modeller
native çağrıları bozuyor (qwen3 8B → `text`), bazılarında text modu Ollama'nın kendi parser'ı engelliyor
(qwen35-coder → `native`). Ölçümler: [docs/KARARLAR.md](docs/KARARLAR.md).

`local.model` boşsa kurulu ilk model seçilir. `/model` (veya `/models`) kurulu modelleri bir listede açar:
↑/↓ ile gezilir, yazarak filtrelenir, Enter ile seçilir. Seçimden sonra o modelin ayar paneli açılır
(bağlam / çıktı sınırı / thinking / araç çağrı modu). Değiştirilen değerler `[models."<ad>"]` profiline kaydedilir;
hiçbir şey değiştirmeden Enter mevcut ayarları korur. `/model <ad>` listeyi açmadan seçer.

Kısayollar: `Enter` gönder, `Alt+Enter` yeni satır, `Esc` cevabı durdur, `Tab` build → plan → bypass
(bypass: araçlar onay sormaz, yasak kuralları geçerli),
`Shift+Tab` local/cloud, `/help` komut listesi.
`general.provider = "fake"` ayarı her iki tarafta da sahte sağlayıcıyı kullanır (Ollama gerekmez).

## Neden?

opencode gibi araçlar bulut modellerine göre tasarlanmış. 8 GB ekran kartında çalışan 8B bir model
ve 16K bağlamla kullanıldığında tek kelimelik bir mesaj bile bağlamın %89'unu harcıyor.
Ayrıntılar ve ölçümler: [docs/GEREKCE.md](docs/GEREKCE.md)

## Plan

Mimari, local/cloud tarafları, `/settings` ekranı, durum çubuğu ve yol haritası:
[docs/PLAN.md](docs/PLAN.md)

## Hedef özellikler

- **Local (Ollama):** native API, istek başına `num_ctx`, yalın prompt (≤ 2.000 token),
  gerçek token sayımı, VRAM hesabı, GPU/VRAM/sıcaklık izleme
- **Cloud (OpenRouter):** model kataloğu, maliyet ve kredi takibi, oturum bütçesi, API key keyring'de
- **Terminal arayüzü:** sohbet, araç çağrıları, izin diyaloğu, `/settings`, `/model`, `/tokens`, `/doctor`
