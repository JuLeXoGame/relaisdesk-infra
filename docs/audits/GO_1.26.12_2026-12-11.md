# Passage à Go 1.26.12 — 11 décembre 2026

## Déclencheur

La CI (`govulncheck`) de relaisdesk-infra#20 a signalé de nouveaux avis sur la
bibliothèque standard de Go, publiés le 10–11 décembre 2026, corrigés dans
**Go 1.26.12** et **Go 1.27.5** :

| Avis | Paquet | Nature |
| --- | --- | --- |
| [GO-2026-7052](https://pkg.go.dev/vuln/GO-2026-7052) | net/http/httputil | voir l'avis |
| [GO-2026-7051](https://pkg.go.dev/vuln/GO-2026-7051) | net/http | voir l'avis |
| [GO-2026-7049](https://pkg.go.dev/vuln/GO-2026-7049) | net/http | connexion HTTP/2 d'un proxy HTTPS réutilisée sous l'autorité de la cible |
| [GO-2026-7039](https://pkg.go.dev/vuln/GO-2026-7039) | mime/multipart | en-têtes Content-Disposition volumineux retenus en mémoire |
| [GO-2026-7038](https://pkg.go.dev/vuln/GO-2026-7038) | encoding/json | voir l'avis |
| [GO-2026-7037](https://pkg.go.dev/vuln/GO-2026-7037) | net/http, mime/multipart | allocations excessives lors de l'analyse des types de média |

Chemins atteints dans l'API selon la CI : `AdminUploadInvoiceHandler`
(formulaire multipart, réservé à l'administration), client HTTP vers OKX et
vérification des jetons Google.

## Exposition au 11 décembre 2026

- **API en production** : compilée le 10 décembre avec Go 1.27.4 (toolchain
  locale plus récente que le minimum du `go.mod`). `govulncheck -mode=binary`
  y relève les 6 avis ci-dessus.
- **Logiciels publiés le 10 décembre** : Windows compilés avec Go 1.27.4, Linux
  (WSL) et macOS (CI) avec Go 1.26.11. Concernés côté client HTTP jusqu'à leur
  prochaine reconstruction.

## Changement

- `go 1.26.12` dans tous les `go.mod` ; CI (`go-regressions`, `build-macos`,
  `package-macos-verified-engine`) et `scripts/setup-wsl-go.sh` en 1.26.12.
- Les prochaines compilations locales de l'API et des logiciels doivent fixer
  la toolchain : `GOTOOLCHAIN=go1.26.12` (ou une toolchain locale ≥ 1.27.5),
  puis vérifier `go version <binaire>` et `govulncheck -mode=binary`.

## Reste à faire

- Redéployer l'API compilée avec Go 1.26.12.
- Republier les logiciels reconstruits avec Go 1.26.12 (WSL : relancer
  `scripts/setup-wsl-go.sh`).

## Complément : passage à Go 1.27.5 (11 décembre 2026)

`govulncheck -mode=binary` sur l'API compilée avec Go 1.26.12 relève encore
[GO-2026-7038](https://pkg.go.dev/vuln/GO-2026-7038) (`encoding/json/v2`,
consommation mémoire), corrigé seulement dans **Go 1.27.5** ; l'analyse du
code source de la CI ne le voit pas atteint, mais les symboles sont présents
dans l'exécutable. L'API de production tournait déjà sur la branche 1.27
(1.27.4). Le projet passe donc à **Go 1.27.5** : `go.mod`, CI et
`scripts/setup-wsl-go.sh`. Les compilations fixent `GOTOOLCHAIN=go1.27.5`.
