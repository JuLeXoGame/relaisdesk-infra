# Publication des logiciels RelaisDesk 1.0.0 — 10 décembre 2026

Reconstruction des douze programmes à télécharger, à la demande de l'exploitant,
en restant en version **1.0.0**. Elle embarque les correctifs de dépendances du
client publiés depuis le 2 décembre (`url` 2.5.9 — RUSTSEC-2026-0592,
`serde_json` 1.0.157, `rustls-webpki` 0.103.16 et certificats racine
`webpki-roots` 1.0.12) et, dans le Technicien, l'option « appareil de confiance
avec Google ».

## Sources

| Composant | Révision |
| --- | --- |
| Moteur client | [relaisdesk a4d0e88446127f557f88eff7c39d2d3eb1dbc92b](https://github.com/JuLeXoGame/relaisdesk/tree/a4d0e88446127f557f88eff7c39d2d3eb1dbc92b) (arbre identique à `8113aae97`) |
| Lanceurs Go | relaisdesk-infra `main` ; sources `installer/` identiques à `111ca3b` |
| Serveur (lien AGPL) | [rustdesk-server 44aeea578ff77f992212e1a78c335d3f1523d041](https://github.com/JuLeXoGame/rustdesk-server/tree/44aeea578ff77f992212e1a78c335d3f1523d041) |

## Construction

- **Windows** : moteur Sciter compilé localement par
  `scripts/build-rustdesk-windows.ps1` (Rust 1.99.1, `inline,vram,hwcodec`), puis
  `scripts/build-windows-test-release.ps1 -Version 1.0.0` (tests et `go vet`
  des deux lanceurs réussis, NSIS). Les charges utiles des deux installateurs
  sont identiques aux exécutables portables. Moteur portable
  `8e1129ab43c9978893db1de7489d9a63154a2771a7197ef04e085f5e056fe6dd`, moteur natif
  (service) `dd867789c637e86cb50a5388e93e53f2651ece8a306054ee59c2e48fc55b1b4c`.
  Les tests Rust locaux ont été sautés : la CI du même arbre (exécution
  48398387666, Windows x64) les a passés.
- **Linux** : paquet moteur `rustdesk-1.4.9-x86_64.deb` de l'exécution nightly
  [48449302204](https://github.com/JuLeXoGame/relaisdesk/actions/runs/48449302204)
  sur `a4d0e88` (ports vcpkg du fork : AOM 3.14.1, libvpx, libyuv statiques),
  au lieu de l'ancien environnement WSL qui n'existe plus. Comme le 29 octobre :
  RPATH de `librustdesk.so` fixé à `$ORIGIN`, dépendances de base déclarées par
  `scripts/set-linux-native-dependencies.py`, révision interne
  `1.4.9-1relaisdesk20261210`. Contrôles : `ldd -r` sans manque, aucune
  dépendance dynamique AOM/VPX/libyuv, glibc requise ≤ 2.27. Lanceur Flutter
  inchangé (`58ef1e98…`). Empreintes : DEB `a78066e7…b011c6`, bibliothèque
  `e36b01bc…4b4669`. Lanceurs construits par `scripts/build-linux-test-release.sh`
  sous WSL (Go 1.26.11) ; les deux binaires de tests générés réussissent ; DEB
  `1.0.0` identiques aux exécutables, `ldd -r` sans manque.
- **macOS** : les quatre DMG de l'exécution
  [48411446985](https://github.com/JuLeXoGame/relaisdesk-infra/actions/runs/48411446985)
  (client `a4d0e88`, ARM64 et Intel, `MACOS_PACKAGE_VERIFIED` ×4), dont les
  lanceurs sont identiques à `main`.

## Manifeste et publication

- Manifeste signé avec la clé Ed25519 `release-1`, version **1.0.0**, date
  `2026-12-10T02:36:26Z`, 12 programmes + `SHA256SUMS.txt`, SHA-256
  `f3789a038f344d1374bfd043241ea1e5ecd5a883852d3243a7d9dee388f9045d`. Vérifié
  par l'outil Go puis par `scripts/verify-downloads-20261210.py`, en local et sur
  le serveur.
- Transfert par SSH avec contrôle d'empreinte fichier par fichier (connexion
  locale instable, reprise par `sftp reput`).
- Bascule par `scripts/deploy-downloads-20261210.sh`, exécutée comme tâche
  systemd détachée : `DOWNLOAD_DEPLOY_OK`. `CLIENT_SOURCE_URL` et
  `SERVER_SOURCE_URL` de l'API pointent sur les révisions ci-dessus.
- Retour arrière : `/opt/relaisdesk/deployments/downloads-20261210-Ols30XCP`
  (téléchargements précédents et `api.env`).

## Contrôles finaux

API saine (1.0.0, base connectée, aucun redémarrage automatique, aucun
avertissement) ; manifeste servi identique au manifeste signé ; les douze
empreintes vérifiées sur Oracle ; huit programmes Windows/Linux et
`SHA256SUMS.txt` servis (HTTP 206) ; DMG toujours réservés aux bêta-testeurs
(HTTP 403). Miroir local `relaisdesk/downloads/` actualisé (hors Git, OVH
redirige vers Oracle : aucun envoi OVH).

| Programme | SHA-256 |
| --- | --- |
| RelaisDesk_Portable.exe | `556030f5600f82dea9fb93946d345c6a6a5895f3dbfc284f1f09872003c19649` |
| RelaisDesk_Setup.exe | `254a45c3ae9c471a33d795b2769c0985da1e4e052ed3cd2304abd2b679d8c8d0` |
| RelaisDesk_Technicien_Portable.exe | `a1d51324d0c1770aed24f3ef29c49baccb0bc6b5e9456d3cf923f3d7ce77930b` |
| RelaisDesk_Technicien_Setup_1.0.0.exe | `680810f6f3c51f7f7f3a9cdfaf10fa2626c787cc6c1d480e2e83bbf48a5e72c6` |
| RelaisDesk_Technicien.deb | `797050a353004d28a51e4c07902818c320f0a2315c72475921bfc7c2643ead3d` |
| RelaisDesk_Technicien_Linux | `9c743fe298b0e953f4dba6bd0620ea105ed43cd54f644e4155238b09436d02b9` |
| RelaisDesk_viewer.deb | `8041eb93bfe20aa60efa1eac5950b27cb0d25ecc1f503e1220bc6375d624cadc` |
| RelaisDesk_Viewer_Linux | `1c14ad92b43bc42e5508e8d48fd1517b81da0c259ca994319a98f50288d8d8e7` |
| RelaisDesk_Mac.dmg | `3fc5762a630f0a4bb313260b4ee44c169b7db4cef6e9fc1f4fe498591d1d7fea` |
| RelaisDesk_Mac_Intel.dmg | `8b20b8efc45b7376329594296c88ba08d3482b11ad20319e1413a837ee12c3d1` |
| RelaisDesk_Technicien_Mac.dmg | `d3805576f54445159070d0cd0d0b7178303da6dac8d5029a025988ee6ba5a8d3` |
| RelaisDesk_Technicien_Mac_Intel.dmg | `a511b77a1b833eb83c1006362b33add83b8e351f429678e57571ee3d9860324b` |

Limites : aucune session distante complète entre deux postes n'a été testée ;
exécutables Windows sans Authenticode, macOS signés ad hoc. La version restant
1.0.0, une application installée qui compare seulement le numéro de version
peut nécessiter un remplacement manuel pour recevoir ce lot.
