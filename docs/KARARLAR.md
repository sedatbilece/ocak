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
