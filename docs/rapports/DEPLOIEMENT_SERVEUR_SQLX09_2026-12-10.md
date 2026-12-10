# Déploiement serveur — hbbs/hbbr sqlx 0.9 et maintenance système — 10 décembre 2026

Suite de l'audit `docs/audits/AUDIT_SECURITE_2026-12-10.md` (points 1 et 2),
réalisé à la demande de l'exploitant.

## hbbs/hbbr : SQLite corrigé (RUSTSEC-2026-0459)

- Source : [rustdesk-server#6](https://github.com/JuLeXoGame/rustdesk-server/pull/6),
  fusionnée en `44aeea578ff77f992212e1a78c335d3f1523d041`. `sqlx` 0.8.6 → 0.9.1,
  `libsqlite3-sys` 0.30.1 → 0.40.0 (SQLite 3.54.1 embarqué), `serde` avec `derive`
  explicite. Aucun changement dans `src/database.rs`. Exception CI retirée.
- Contrôles : `cargo test --locked` (dont 10 000 écritures/lectures SQLite) et
  `cargo audit --deny unsound` sans exception, en local et en CI.
- Binaires : artefact `relaisdesk-server-linux-amd64` du run
  [48442917367](https://github.com/JuLeXoGame/rustdesk-server/actions/runs/48442917367)
  (commit fusionné), digest `sha256:531a764ed2cc427d2661729ad17073fc6e7e18c68418bff3fb9e30c606a0b810`.
  - `hbbs` `d7786df8d734ee7b463778e3d79842bb426073b21a179790eff31348b8bafea8`
  - `hbbr` `12d6dae8dda20b4a25fc6572e004baad0ff009c72f8e3f3241a5e754a0dc1b1d`
- Script : `scripts/deploy-server-sqlx09-20261210.sh` (dérivé de celui du 23/10 :
  image construite sur l'image en service, sauvegarde de `data/`, bascule
  Compose, retour arrière automatique).
- Résultat : bascule à 00:58 UTC, image `relaisdesk/rustdesk-server:sqlx09-20261210-amd64`.
  Clé publique hbbs, variables d'autorisation, fichiers API/nginx/WireGuard et
  téléchargements inchangés ; API non redémarrée par la bascule.
- Retour arrière : `/opt/relaisdesk/deployments/server-sqlx09-20261210-77DiDXxF`
  (`docker-compose.previous.yml`, `env.previous`, `data.before.tar.gz`) ; l'image
  précédente `security-20261202-amd64` est conservée.

Remarques :

- Les binaires de la CI sont compilés sur Ubuntu 24.04 et l'image d'exécution est
  Debian 12 (glibc 2.36). Le chargeur signale deux symboles faibles absents
  (`pidfd_getpid`, `pidfd_spawnp`, glibc 2.39) : la bibliothèque standard Rust s'en
  passe, hbbs ne lance aucun processus, et `hbbs --help` sort en 0. Sans effet.
- `Failed to get machine uid` au démarrage de hbbs : l'image n'a pas de
  `/etc/machine-id` ; message déjà présent avec les images précédentes, sans effet.

## Maintenance système

- 11 paquets mis à jour (`libc6` et dérivés 2.35-0ubuntu3.19, `dbus` 1.12.20-2ubuntu4.3,
  `tar`, `libpopt0`) ; plus aucune mise à jour en attente.
- Redémarrage à 01:01 UTC (≈ 1 min 30 d'interruption), noyau `6.8.0-1071-oracle`
  chargé, `/var/run/reboot-required` absent.
- Revenus seuls : `relaisdesk-api` (0 redémarrage, aucun avertissement),
  nginx, Docker (hbbs, hbbr, auridose `healthy`), WireGuard (2 pairs), MariaDB,
  PHP-FPM, minuterie de sauvegarde, SSH. Aucun service en échec.
- Vérifications externes : santé de l'API 200 sur les deux domaines,
  relaisdesk.fr et informatiqueadomicile03.fr 200, ports 21115-21117 ouverts,
  téléchargement Windows servi (206), macOS toujours réservé aux bêta-testeurs (403).
- Pare-feu inchangé (règles persistantes rechargées, `REJECT` final).
