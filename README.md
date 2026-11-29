# ocak

Terminal üzerinde çalışan, yerel (Ollama) ve bulut (OpenRouter) modellerle kullanılan bir kodlama ajanı.
Go ile yazılır, tek `.exe` olarak dağıtılır.

> Durum: **Aşama 1 (local çekirdek)**. Local taraf Ollama'ya native API ile bağlanıyor; cloud taraf
> Aşama 6'ya kadar sahte sağlayıcıyı kullanıyor. Araçlar (dosya okuma/yazma, bash) Aşama 2'de.

## Derleme ve çalıştırma

Go 1.27+ gerekir (`go.mod` ile aynı).

```powershell
go build -ldflags "-X main.version=0.0.2-stage1" -o bin\ocak.exe .\cmd\ocak
.\bin\ocak.exe                # arayüzü açar
.\bin\ocak.exe -init-config   # %APPDATA%\ocak\config.toml dosyasını varsayılanlarla oluşturur
.\bin\ocak.exe -version
go test ./...
```

Gerçek Ollama ile entegrasyon testi (sunucu açık olmalı):

```powershell
$env:OCAK_OLLAMA_MODEL = "huihui_ai/qwen3-abliterated:8b"; go test ./internal/provider/ollama -run Real -v
```

`local.model` boşsa kurulu ilk model seçilir. `/model` (veya `/models`) kurulu modelleri bir listede açar:
↑/↓ ile gezilir, yazarak filtrelenir, Enter ile seçilir. Seçimden sonra o modelin ayar paneli açılır
(bağlam / çıktı sınırı / thinking). Değiştirilen değerler `[models."<ad>"]` profiline kaydedilir;
hiçbir şey değiştirmeden Enter mevcut ayarları korur. `/model <ad>` listeyi açmadan seçer.

Kısayollar: `Enter` gönder, `Alt+Enter` yeni satır, `Esc` cevabı durdur, `Tab` build/plan,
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
