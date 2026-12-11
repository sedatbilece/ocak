# ocak 🔥

**Küçük yerel modellerle gerçekten çalışan bir terminal kodlama ajanı.**

ocak, Ollama'da çalışan 8–9B'lik modellerle ve OpenRouter üzerinden bulut modelleriyle kod okuyan,
düzenleyen ve komut çalıştıran bir terminal ajanıdır. Go ile yazılır, tek bir `.exe` olarak dağıtılır.

## Neden ocak?

opencode gibi araçlar bulut modelleri için tasarlanmış. 8 GB ekran kartında 8B bir model ve 16K bağlamla
kullanıldığında, tek kelimelik bir mesaj bile system prompt ve araç tanımları yüzünden bağlamın **%89'unu**
harcıyor; Ollama bağlamı sessizce 8K'da kesiyor, doluluk görünmüyor, model CPU'ya taştığında kimse haber vermiyor.

ocak bu sorunları baştan hedef alır:

| Sorun | ocak'ın cevabı |
|---|---|
| Prompt bağlamı yiyor | Yalın prompt + 10 araç ≈ **1.600 token** ("merhaba" dahil, sınır 2.000) |
| Bağlam sessizce kesiliyor | `num_ctx` her istekte gönderilir, kırpılma tespit edilip uyarılır |
| Doluluk görünmüyor | Durum çubuğunda Ollama'nın gerçek token sayısıyla bağlam göstergesi |
| Uzun oturumlar taşıyor | Eski araç çıktıları kısaltılır, eski turlar özetlenir |
| VRAM / CPU'ya taşma | Canlı GPU, VRAM, sıcaklık; taşmada uyarı ve sığacak bağlam önerisi |
| Küçük modelin araç çağrıları bozuk | Model başına native / text çağrı modu, toleranslı parser, esnek `edit` eşleşmesi |

Ölçümler ve ayrıntılı gerekçe: [docs/GEREKCE.md](docs/GEREKCE.md)

## Özellikler

- **Ajan döngüsü:** model → araç → model, adım sınırı ve tekrar koruması, `Esc` ile anında iptal.
- **Araçlar:** `read`, `grep`, `glob`, `ls`, `symbols` (kod haritası), `edit`, `multiedit`, `write`,
  `bash` (arka planda iş desteğiyle), `todo`. Düzenlemeden sonra otomatik kontrol (`go vet` / `gofmt`,
  `py_compile`, `node --check`, JSON) ve sorunlar modele geri bildirilir.
- **PDF (isteğe bağlı araç):** `pdf` Markdown/HTML dosyasını Edge/Chrome ile çevrimdışı PDF'e çevirir;
  `/set local.tools read,write,…,pdf` ile açılır.
- **Modlar:** `build` (her şey, değişiklikler onaylı), `plan` (yalnız okuma), `bypass` (onaysız; yasak kuralları geçerli).
- **İzinler:** yazma ve komutlar önce sorar; salt-okur komutlar (`git status`, `Get-ChildItem` …) sormaz;
  çalışma klasörü dışına yazma varsayılan yasak.
- **Model yönetimi:** `/model` ile kurulu modeller arasında seçim, model başına bağlam / çıktı / thinking /
  araç çağrı modu profili, her bağlam için tahmini VRAM.
- **Ayarlar ve görünüm:** `/preferences` (ya da `/prefs`, `/settings`) sekmeli ekranı ya da `/set anahtar değer`;
  her şey `config.toml`'a yazılır. Görünüm sekmesinde 8 hazır tema (ocak, ember, ocean, forest, nord, gruvbox,
  mono, contrast), tek tek renk değiştirme, ocak'ın kendi arka planı, giriş kutusu yüksekliği, çerçeve stili,
  çıktı/diff satır sayısı, tekerlek adımı ve fare yakalama; renkler kaydetmeden önce canlı önizlenir.
- **Windows'a özen:** PowerShell UTF-8 çıktısı, UTF-16 / BOM'lu dosyaları bozmadan düzenleme.

## Durum

Geliştirme aşamasında (Aşama 6 tamamlandı). Yerel taraf ve bulut tarafı (OpenRouter) kullanılabilir:
`Shift+Tab` ile geçilir, `/key` ile API key girilir (Windows hesabına bağlı şifreli saklanır), `/model` ile
model seçilir (★ favoriler en üstte). Durum çubuğunda istek ve oturum maliyeti, oturum bütçesi, kalan kredi
ve prompt önbelleği isabeti görünür. Aşama 7'de tema ve `/preferences` eklendi; sıradaki: `/doctor`, oturuma devam, build.

Yol haritası: [docs/PLAN.md § 11](docs/PLAN.md#11-yol-haritası)

## Kurulum

Gereksinimler: Go 1.27+, [Ollama](https://ollama.com) (0.40+ önerilir), isteğe bağlı NVIDIA sürücüsü (`nvidia-smi`).

Her terminalden `ocak` diye çağırmak için kur (yönetici gerekmez). Betik derler, `%LOCALAPPDATA%\Programs\ocak`
klasörüne kopyalar ve bu klasörü kullanıcı PATH'ine bir kez ekler. Güncellemek için aynı komutu yeniden çalıştır;
ocak açıkken de çalışır.

```powershell
powershell -ExecutionPolicy Bypass -File .\scripts\install.ps1
```

`-NoPath` PATH'e dokunmaz, `-InstallDir <klasör>` başka yere kurar, `-Uninstall` exe'yi ve PATH girdisini kaldırır
(config ve kayıtlı key `%APPDATA%\ocak`'ta kalır).

Kurmadan, yalnızca derlemek için:

```powershell
go build -o bin\ocak.exe .\cmd\ocak
```

```powershell
.\bin\ocak.exe -init-config
```

```powershell
.\bin\ocak.exe
```

`-init-config`, `%APPDATA%\ocak\config.toml` dosyasını varsayılanlarla oluşturur. Diğer bayraklar:
`-config <yol>`, `-side local|cloud`, `-version`.

`local.model` boşsa kurulu ilk model seçilir. Önerilen model: **Qwen3.5 9B** (coding Modelfile'ı ile,
48K bağlam 8 GB VRAM'e sığar, düzenleme değerlendirmesinde 9–10/10).

## Kullanım

| Tuş | İş |
|---|---|
| `Enter` / `Alt+Enter` | Gönder / yeni satır |
| `Esc` | Cevabı veya aracı durdur |
| `Tab` | Mod: build → plan → bypass |
| `Shift+Tab` | Taraf: local ↔ cloud |
| `PgUp` / `PgDn` | Sohbeti kaydır |

`/` yazınca komut menüsü açılır: ↑/↓ seç, Tab tamamla, Enter çalıştır, Esc kapat.

| Komut | İş |
|---|---|
| `/model`, `/model <ad>` | Model seç ve profilini ayarla |
| `/preferences` (`/prefs`, `/settings`), `/set`, `/get` | Tema, renkler ve tüm ayarları görüntüle ve değiştir |
| `/tokens` | Son isteğin token dökümü |
| `/mode`, `/side` | Mod ve taraf değiştir |
| `/clear`, `/quit` | |
| `/help`, `/help <komut>` | Komut listesi ve kullanım; tek komutun ayrıntısı |

Araç onayında: `[y]` evet, `[n]` hayır, `[a]` bu oturumda hep, `[esc]` hayır ve turu bitir.

## Belgeler

| Belge | İçerik |
|---|---|
| [docs/GEREKCE.md](docs/GEREKCE.md) | Neden ayrı bir harness, ölçülen sorunlar |
| [docs/PLAN.md](docs/PLAN.md) | Mimari, ekranlar, ayarlar, yol haritası |
| [docs/KARARLAR.md](docs/KARARLAR.md) | Alınan kararlar ve ölçüm sonuçları |
| [docs/ARAC-ADAYLARI.md](docs/ARAC-ADAYLARI.md) | Araç adayları ve seçimi |
| [CLAUDE.md](CLAUDE.md) | Geliştirme notları: derleme, testler, kurallar |
