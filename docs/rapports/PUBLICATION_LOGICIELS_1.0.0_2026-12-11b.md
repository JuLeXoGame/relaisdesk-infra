# Republication des logiciels RelaisDesk 1.0.0 — 11 décembre 2026 (seconde publication du jour)

Republication des douze programmes en **1.0.0**, pour :

- le choix « au début / à la fin » et l'empreinte bancaire des tarifs horaires
  (relaisdesk-infra#20) dans l'application Technicien : moment du paiement des
  tarifs, choix du plafond et montant bloqué dans « Connexion & Prestation »,
  avertissement avant le plafond, états de l'empreinte et « Débiter le
  montant » dans l'onglet Prestations ;
- Go **1.27.5** (relaisdesk-infra#21, #22 : GO-2026-7037 à GO-2026-7052). La
  publication précédente du même jour était compilée en Go 1.27.4 (Windows) et
  1.26.11 (Linux, macOS).

Moteurs RustDesk inchangés (mêmes empreintes que le 10 décembre).

## Construction

- Sources : relaisdesk-infra `6534969` (`main`).
- **Windows** : `scripts/build-windows-test-release.ps1 -Version 1.0.0` avec
  `GOTOOLCHAIN=go1.27.5`, moteurs portable `8e1129ab…6fe6dd` et natif
  `dd867789…b1b4c`. Tests et `go vet` réussis ; charges utiles des installateurs
  (extraites par 7-Zip) identiques aux exécutables portables ; exécutables
  identifiés `go1.27.5`.
- **Linux** : `scripts/build-linux-test-release.sh` sous WSL, Go 1.27.5 installé
  par `scripts/setup-wsl-go.sh`, paquet moteur `a78066e7…b011c6`. Binaires de
  tests exécutés depuis les sources : réussis ; `ldd -r` sans manque ;
  exécutables `go1.27.5`.
- **macOS** : exécution
  [48672379568](https://github.com/JuLeXoGame/relaisdesk-infra/actions/runs/48672379568)
  (Go 1.27.5). Le job ARM a d'abord été annulé faute de machine GitHub
  (« not acquired by Runner »), puis relancé avec succès ;
  `MACOS_PACKAGE_VERIFIED` ×4, sommes de contrôle des DMG vérifiées.

## Manifeste et publication

- Manifeste signé (clé Ed25519 `release-1`), version **1.0.0**, date
  `2026-12-11T01:01:08Z`, 12 programmes + `SHA256SUMS.txt`, SHA-256
  `bab9189c508e10292f25f9fd6246b701a936199c2c9bf0df737ae9c3ce1df3c1`. Vérifié
  en local et sur le serveur.
- Bascule `scripts/deploy-downloads-20261211b.sh` en tâche systemd détachée :
  `DOWNLOAD_DEPLOY_OK`.
- Retour arrière : `/opt/relaisdesk/deployments/downloads-20261211b-9RVdtl4l`.

## Contrôles finaux

Manifeste servi identique au manifeste signé ; huit programmes Windows/Linux et
`SHA256SUMS.txt` servis (HTTP 206, premier Mo du Technicien portable identique) ;
DMG réservés aux bêta-testeurs (HTTP 403) ; API saine. Miroir local
`relaisdesk/downloads/` actualisé (hors Git).

| Programme | SHA-256 |
| --- | --- |
| RelaisDesk_Portable.exe | `be7ee00bbad7b7b52e305043bc7b154a0d815488b4cd5a5fd1ddd5edba57e7ca` |
| RelaisDesk_Setup.exe | `7cf912d8c826b706695fa848e6637f077749120cda843342fd3236a2faada1cb` |
| RelaisDesk_Technicien_Portable.exe | `fd2ae7ec11f1ad87b437acd8fcd1907ed643f7b133991ba13514cc30a4101aa6` |
| RelaisDesk_Technicien_Setup_1.0.0.exe | `0da6ae53a7d2bf927db062e840417079dfd7acdb4e61b588d1fb3e59e754c826` |
| RelaisDesk_Technicien.deb | `dbc102640cc468689ab654ff23bf6201f6230929a6eb0e77e3a8b14fd5302260` |
| RelaisDesk_Technicien_Linux | `0fee2403df15a9d75e3f6e1eca1f1fc0f8c56ccb20abac03604a66a92fd66702` |
| RelaisDesk_viewer.deb | `0d5d59f843643d161218037b7d396e538a4effe7f42538545359f51f65f126e5` |
| RelaisDesk_Viewer_Linux | `227288639ce1d6cdcdb3d60cee3097c4dda12d332b1bdbfdd0288c99ff221035` |
| RelaisDesk_Mac.dmg | `b7181cf9fd2f33d83007aceaf4687281c749235f551b873e2e250180d767361f` |
| RelaisDesk_Mac_Intel.dmg | `fddee11957e20d6ff4c81f3789c5c3a0d8888bec5810af461171493bf35389c8` |
| RelaisDesk_Technicien_Mac.dmg | `9252c19fecccd03fecd0e35663fe1f97ca15276fef84035c7888a263fc4496af` |
| RelaisDesk_Technicien_Mac_Intel.dmg | `a93750fb4a254d84d2818a0438080d342b8d61bd9c088810a6abaa26a1193a3b` |
