# Publication des logiciels RelaisDesk 1.0.0 — 11 décembre 2026 (heure de Paris)

Republication des douze programmes, à la demande de l'exploitant, en restant en
version **1.0.0**. Seuls les lanceurs Go changent depuis la publication du
10 décembre : nouvel onglet « Prestations & paiements » du Technicien (étapes,
catalogue en grille, badges), prénom et nom des techniciens dans « Équipe &
droits », sections à contour épais. Les moteurs RustDesk sont repris tels quels
(mêmes empreintes que le 10 décembre).

## Sources

| Composant | Révision |
| --- | --- |
| Lanceurs Go | relaisdesk-infra `b17d004` (`main`) |
| Moteur client | [relaisdesk a4d0e88446127f557f88eff7c39d2d3eb1dbc92b](https://github.com/JuLeXoGame/relaisdesk/tree/a4d0e88446127f557f88eff7c39d2d3eb1dbc92b) (inchangé) |
| Serveur (lien AGPL) | [rustdesk-server 44aeea578ff77f992212e1a78c335d3f1523d041](https://github.com/JuLeXoGame/rustdesk-server/tree/44aeea578ff77f992212e1a78c335d3f1523d041) (inchangé) |

## Construction

- **Windows** : `scripts/build-windows-test-release.ps1 -Version 1.0.0` avec les
  moteurs du 10 décembre (portable `8e1129ab…6fe6dd`, natif `dd867789…b1b4c`,
  empreintes revérifiées). Tests et `go vet` des deux lanceurs réussis. Les
  charges utiles des installateurs (extraites par 7-Zip) sont identiques aux
  exécutables portables.
- **Linux** : `scripts/build-linux-test-release.sh` sous WSL (Go 1.26.11) avec le
  paquet moteur du 10 décembre (`a78066e7…b011c6`, bibliothèque
  `e36b01bc…4b4669`, lanceur `58ef1e98…`). Binaires de tests exécutés depuis le
  dossier des sources : réussis. `ldd -r` sans manque.
- **macOS** : exécution
  [48635072506](https://github.com/JuLeXoGame/relaisdesk-infra/actions/runs/48635072506)
  sur `b17d004`, ARM64 et Intel réussis, `MACOS_PACKAGE_VERIFIED` ×4, sommes
  de contrôle des DMG vérifiées.

## Acceptation des conditions de prestations

Le bouton web « Enregistrer mon acceptation » n'envoyait rien (case à cocher
peu visible, envoi bloqué par le navigateur) ; corrigé par relaisdesk-infra#16
(fichiers OVH : `relaisdesk/client/index.html`, `services.js`, `styles.css`).
L'application n'a pas de case : un test appuie sur « Accepter les conditions »
et vérifie la requête envoyée (version et empreinte fournies par l'API) puis
le rechargement de l'onglet.

## Manifeste et publication

- Manifeste signé (clé Ed25519 `release-1`), version **1.0.0**, date
  `2026-12-10T21:15:09Z`, 12 programmes + `SHA256SUMS.txt`, SHA-256
  `2d6d0048b3e77344bdda1efd00484fb4de18def558418d66bb5c8e50805367eb`. Vérifié
  en local et sur le serveur (`DOWNLOADS_VERIFIED`).
- Transfert SSH avec contrôle d'empreinte fichier par fichier.
- Bascule `scripts/deploy-downloads-20261211.sh` en tâche systemd détachée :
  `DOWNLOAD_DEPLOY_OK`. Liens AGPL inchangés.
- Retour arrière : `/opt/relaisdesk/deployments/downloads-20261211-lDVqxSpC`.

## Contrôles finaux

Manifeste servi identique au manifeste signé ; huit programmes Windows/Linux et
`SHA256SUMS.txt` servis (HTTP 206, premier Mo du Technicien portable identique) ;
DMG réservés aux bêta-testeurs (HTTP 403) ; API saine. Miroir local
`relaisdesk/downloads/` actualisé (hors Git ; OVH redirige vers Oracle).

| Programme | SHA-256 |
| --- | --- |
| RelaisDesk_Portable.exe | `2d225228f3bf9787d7cb953fb2e10e7553893021c499a39d71d14051f122a859` |
| RelaisDesk_Setup.exe | `7d94a65b223da0495262eb8757d87b4ad27138abb5b6d489e7527966df1fc5a5` |
| RelaisDesk_Technicien_Portable.exe | `8449c7912b5fb11c295bb11757203a7f4fa9e1c5fd1163fd88bfe8726f624ee1` |
| RelaisDesk_Technicien_Setup_1.0.0.exe | `49bcb2ada920aee2aad9f39c234047d003f6582cbfc8119619e3ac3e455b25f7` |
| RelaisDesk_Technicien.deb | `162826898188206dd01e715403b4a1e07d8bc14d1917f8c29913a08b3eae6994` |
| RelaisDesk_Technicien_Linux | `5866ff4cb44ded71f498b34bc9d1e1bee426c4125435f902dc03f2fa1e8adf5f` |
| RelaisDesk_viewer.deb | `e9c976e73be34966ef4ac2cfc417b318a3644487a1511a34dbcf8a6d62667e51` |
| RelaisDesk_Viewer_Linux | `3c0bb370362752b336a5422331f500cbf7be5d178daa55581e911fa262e527b4` |
| RelaisDesk_Mac.dmg | `c94942298d1b9cc1df8176b28a6cdfaffcb541230e5729175ffb7bc5751ae770` |
| RelaisDesk_Mac_Intel.dmg | `bc27a2653b34ad993c65c0900bd91f414b718bbd462bfec162a453fee3ec2d7f` |
| RelaisDesk_Technicien_Mac.dmg | `d0238c41fd197af7058a11c5791226bd6a5107131149c4b4f2e0f38f84192fd5` |
| RelaisDesk_Technicien_Mac_Intel.dmg | `da0c6f416981da3b27139892a51a5906e14cd7a2e761e90fed942a19a163a4e2` |
