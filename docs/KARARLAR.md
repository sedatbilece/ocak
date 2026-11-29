# Kararlar

| Tarih | Konu | Karar |
|---|---|---|
| 28.11.2026 | Proje adı | `ocak` — modül `github.com/sedatbilece/ocak`, komut `ocak` |
| 28.11.2026 | Dil | Kod, yorumlar, arayüz metinleri ve commit mesajları İngilizce. Planlama belgeleri (`docs/`) Türkçe. |
| 28.11.2026 | Platform | Önce Windows. Kod çapraz platform yazılır; Linux/macOS build'i Aşama 7'de. |
| 28.11.2026 | Hedef terminal | Windows Terminal (tam renk, Unicode, fare). |
| 28.11.2026 | CI | Şimdilik yok; testler yerelde koşar. |
| 28.11.2026 | Aşama 0 kapsamı | Plandaki gibi: config okuma, sohbet + giriş + durum çubuğu iskeleti, sahte sağlayıcıdan stream. Gerçek modele bağlanmaz. |
| 28.11.2026 | Repo | GitHub'da private. |
| 28.11.2026 | Kısayollar | `Tab` build/plan, `Shift+Tab` local/cloud. |
| 28.11.2026 | Local → cloud geçişi | Geçmiş varsa her zaman onay sorulur: geçmişi gönder / boş cloud sohbeti başlat / iptal. Cloud → local onaysız. Ayrıntı: PLAN.md 4.3 |
| 29.11.2026 | Model seçimi (Aşama 1) | `local.model` boşsa kurulu ilk model otomatik seçilir ve not düşülür (config'e yazılmaz). `/model <ad>` seçimi config'e kaydeder; yalnızca `local.model` alanı güncellenir, oturumdaki diğer değişiklikler (taraf, mod, `-side`) yazılmaz. |
| 29.11.2026 | `num_ctx` sınırı | Gönderilen `num_ctx`, modelin `/api/show` ile okunan azami bağlamını aşamaz; aşarsa azamiye indirilir ve kullanıcıya not düşülür. |
| 29.11.2026 | `think` gönderimi | `think` yalnızca `thinking` yeteneği olan modellere gönderilir (Ollama diğerlerinde `think: true`'yu hata ile reddeder). |
| 29.11.2026 | Cloud tarafı (Aşama 1–5) | OpenRouter Aşama 6'da gelene kadar cloud tarafı sahte sağlayıcıyı kullanır; geçiş diyaloğu yine çalışır. |
| 29.11.2026 | Bağlam ölçümü doğrulandı | Ollama 0.20.6'da `prompt_eval_count` önbellekteki öneki de sayıyor (2. turda 146 ≥ 114+12). Gösterge = `prompt_eval_count + eval_count` birebir doğru. "merhaba" = 114 token. |
| 29.11.2026 | Model seçici | `/model` ve `/models` aynı listeyi açar (↑/↓, yazarak filtre, Enter, Esc). `/model <ad>` doğrudan seçer. |
| 29.11.2026 | Model ayar paneli | Listeden model seçilince (aynı model dahil) ikinci adımda bağlam, çıktı sınırı ve thinking seçilir. Başlangıç değerleri o an kullanılan değerlerdir; Enter ile değişiklik yoksa hiçbir şey yazılmaz, değişen alanlar yalnızca `[models."<ad>"]` profiline yazılır. Bağlam seçenekleri modelin azamisini aşamaz, çıktı sınırı her zaman bağlamdan küçüktür. Tam profil düzenleme Aşama 5 `/settings`, `num_ctx` başına VRAM tahmini Aşama 4. |
| 29.11.2026 | Araçlar (Aşama 2) | `read`, `grep`, `glob` (salt okunur, plan modunda da var), `edit`, `write`, `bash`. Toplam araç tanımı ~600 token altında; "merhaba" + system prompt + 6 araç = 770 token (native). `rg` yoksa Go içi arama. |
| 29.11.2026 | İzinler | `read/grep/glob` çalışma klasöründe izinsiz, dışında sorar. `edit/write/bash` varsayılan sorar: `[y]` evet, `[n]` hayır (model devam eder), `[a]` bu oturumda hep, `[esc]` hayır ve turu bitir. Klasör dışına yazma varsayılan yasak. "Hep" izni `bash_deny` ve klasör dışı kuralını aşmaz. |
| 29.11.2026 | Ajan döngüsü | En fazla 25 adım; aynı çağrı 3 kez tekrarlanırsa durur. Boş cevapta ya da araç çağırmadan "yapıyorum" diyen cevapta modele bir kez hatırlatma gider (tur başına en fazla 2). İptalde cevapsız araç çağrılarına "cancelled" sonucu eklenir. |
| 29.11.2026 | `edit` eşleşmesi | Önce birebir. Bulunamazsa: `read`'den kopyalanan satır numaraları atılır; sonra girinti, satır sonu boşluğu ve boş satırlar yok sayılarak aranır. Yalnızca tek eşleşme varsa uygulanır (girinti dosyanınkine çevrilir); birden fazlaysa hata. |
| 29.11.2026 | Araç çağrı modu (ilk ölçüm) | Ölçüm (qwen3 8B, 10 görev × 3 tekrar): native ort. 6.3/10, text ort. 9.0/10. Sebep: model `edit` argümanına dosyadaki tab'ı ham karakter olarak yazıyor, JSON geçersiz oluyor ve Ollama'nın parser'ı çağrıyı sessizce atıyor (boş cevap). Text modda araçlar prompt'ta anlatılır, çağrıyı ocak kendi toleranslı parser'ı ile okur. `auto` = araç desteği varsa native. | (Sonraki satırda model başına ayara çevrildi.)
| 29.11.2026 | Ana model: `qwen35-coder:latest` | Qwen3.5 9B (Q4_K_M) + coding Modelfile'ı (temperature 0.6, top_k 20, top_p 0.95, num_ctx 49152). Hibrit mimari: 32 katmanın yalnızca 8'i tam dikkat (KV önbellekli), gerisi SSM → 48K bağlam GPU'ya sığıyor (6.3 GB, %100 GPU). Ollama 0.40.19 gerekiyor. "merhaba" + prompt + 6 araç = 1.094 token, ~49 tok/s. Aşama 4'teki VRAM hesabı `full_attention_interval`'ı hesaba katmalı. |
| 29.11.2026 | Araç çağrı modu model başına | `local.tool_mode` varsayılanı `auto` (araç desteği varsa native); `[models."<ad>"].tool_mode` ile model başına ezilir, `/model` ayar panelinden de seçilir. Ölçümler (10 görev × 3): qwen35-coder native **10/10**, text **çalışmıyor** (Ollama'nın yerleşik `qwen3.5` parser'ı istekte araç olmasa da `<tool_call>` etiketini yakalıyor, JSON'u okuyamayınca akışı `EOF` ile kesiyor); qwen3 8B native 6.3/10, text 9.7/10. |
| 29.11.2026 | XML araç çağrı formatı | Text parser, Qwen3-Coder/Qwen3.5'in `<function=ad><parameter=x>…</parameter></function>` formatını da okur (`<tool_call>` sarmalı olsun ya da olmasın). Değerler string gelir; araçlar sayıya/bool'a çevirir. |
