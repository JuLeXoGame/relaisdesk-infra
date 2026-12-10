# Audit de sécurité — 10 décembre 2026

Périmètre : API Go et base SQLite, site publié sur OVH (`relaisdesk/` : vitrine,
espace client, portail technicien, administration), serveur Oracle (lecture
seule), dépôts GitHub et dépendances. Les forks RustDesk (client, hbbs/hbbr) ne
sont couverts que par l'audit de leurs dépendances.

Méthode : relecture ciblée du code (contrôle d'accès, authentification,
injections), contrôles en lecture seule sur le serveur et sur les en-têtes HTTP
publiés, résultats de `govulncheck` / `cargo audit` de la CI. Aucun test
d'intrusion actif, aucune modification en production.

## Résultat

**Aucune faille exploitable à distance n'a été trouvée.** Les protections
essentielles sont en place et vérifiées (liste en fin de document). Restent
quatre points à traiter, dont deux côté exploitation du serveur.

| # | Gravité | Sujet | Action |
| --- | --- | --- | --- |
| 1 | Moyenne | Serveur : noyau mis à jour non chargé, 7 mises à jour de sécurité en attente | **Corrigé le 10/12** (11 paquets, redémarrage sur 6.8.0-1071) |
| 2 | Moyenne | hbbs embarque une version de SQLite vulnérable (RUSTSEC-2026-0459) | **Corrigé le 10/12** (sqlx 0.9, SQLite 3.54.1, déployé) |
| 3 | Moyenne | Jeton maître d'administration sans 2FA | Le retirer de la configuration ou le restreindre |
| 4 | — | Espace client sans politique CSP sur les scripts | **Faux positif** : CSP déjà présente dans les pages (voir suivi) |
| 5 | Info | Durcissements mineurs du service et du serveur | Facultatif |

## Suivi des corrections (10 décembre 2026)

- **1** : 11 paquets mis à jour (glibc, dbus, tar, popt), redémarrage à 01:01 UTC sur le
  noyau `6.8.0-1071-oracle`. Plus de redémarrage requis ; API, nginx, Docker, WireGuard,
  MariaDB, PHP-FPM, sauvegardes, hbbs/hbbr et le conteneur auridose sont revenus seuls.
- **2** : [rustdesk-server#6](https://github.com/JuLeXoGame/rustdesk-server/pull/6)
  (`sqlx` 0.9.1, `libsqlite3-sys` 0.40.0, SQLite 3.54.1 embarqué), exception CI retirée.
  Image `relaisdesk/rustdesk-server:sqlx09-20261210-amd64` déployée — voir
  `docs/rapports/DEPLOIEMENT_SERVEUR_SQLX09_2026-12-10.md`.
- **4** : **faux positif, correction annulée.** `client/index.html` et
  `client/login-desktop.html` portent déjà une CSP stricte en balise `<meta>`,
  adaptée à chaque page ; l'audit n'avait relevé que les en-têtes HTTP. La CSP
  ajoutée en en-tête s'est cumulée à celle des pages et a bloqué, une fois publiée
  sur OVH, la remise de la connexion Google aux applications de bureau
  (`connect-src` et `form-action` vers `http://127.0.0.1:<port>/callback`),
  ainsi que les avatars Google. L'en-tête est revenu à `frame-ancestors 'none'`
  (seule directive qu'une balise `<meta>` ne peut pas porter). Le test local ne
  couvrait que `index.html` : toute CSP en en-tête doit désormais être testée
  page par page, y compris `login-desktop.html` avec un faux récepteur local.
- **3** : en attente d'une décision de l'exploitant.

## Détail

### 1. Mises à jour du serveur en attente — Moyenne

`/var/run/reboot-required` est présent (nouveau noyau `linux-image-6.8.0-1071-oracle`,
`dbus`) et `apt` liste 7 mises à jour de sécurité. Les mises à jour automatiques
sont actives mais ne redémarrent pas la machine : le noyau en service n'a pas
les correctifs.

Action : appliquer les mises à jour et redémarrer dans un créneau calme. Le
redémarrage coupe quelques minutes l'API, hbbs/hbbr (prises en main en cours)
et l'autre site hébergé sur la machine. Vérifier ensuite la santé de l'API, les
conteneurs et WireGuard.

### 2. SQLite vulnérable dans hbbs — Moyenne

Exception CI datée (fin le 31/12/2026) pour RUSTSEC-2026-0459 : hbbs utilise
`libsqlite3-sys` 0.30.1 (SQLite < 3.54.0) via `sqlx` 0.8, qui n'acceptait pas
de version corrigée. **Ce blocage est levé** : `sqlx-sqlite` 0.9.1 accepte
`libsqlite3-sys` jusqu'à 0.40. Dans `rustdesk-server`, sqlx n'est utilisé que
dans `src/database.rs` : la migration est limitée. La base de hbbs n'est pas
exposée directement ; le risque concerne des données malveillantes traitées par
SQLite.

Action : passer `rustdesk-server` à sqlx 0.9 avec `libsqlite3-sys` ≥ 0.39,
retirer l'exception, reconstruire et redéployer l'image hbbs.

### 3. Jeton maître d'administration sans 2FA — Moyenne

`POST /api/v1/admin/login` accepte un `admin_token` qui ouvre une session
`master_admin` **sans second facteur**. Il est défini en production
(`ADMIN_TOKEN`, 64 caractères dans `/etc/relaisdesk/api.env`, droits 640
root:relaisdesk). Comparaison en temps constant et limitation des tentatives en
place : il ne se devine pas, mais quiconque obtient ce fichier (sauvegarde,
copie de configuration, accès au serveur) obtient l'administration complète.

Les autres modes de connexion administrateur exigent bien la 2FA : ils
utilisent celle du compte client, qui est active (celle de la licence ADMIN est
désactivée mais n'est pas utilisée quand le compte en a une).

Action recommandée : retirer `ADMIN_TOKEN` de `api.env` (le conserver hors
ligne comme accès de secours, à remettre seulement en cas de besoin), ou
n'accepter ce mode que depuis le serveur lui-même.

### 4. Espace client sans CSP sur les scripts — Faible

En-têtes publiés (vérifiés en ligne) : l'administration et le portail
technicien ont une CSP stricte ; **l'espace client n'a que
`frame-ancestors 'none'`**. C'est pourtant la zone qui détient le jeton de
session du client. Aucune injection HTML exploitable n'a été trouvée dans son
code : c'est une défense en profondeur manquante, pas une faille active.

L'espace client n'a aucun script en ligne ni attribut `on…=` ; il charge
`accounts.google.com/gsi/client` (connexion Google). Proposition pour
`relaisdesk/client/.htaccess` :

```
default-src 'self'; script-src 'self' https://accounts.google.com/gsi/client;
style-src 'self' 'unsafe-inline' https://accounts.google.com/gsi/style https://fonts.googleapis.com;
font-src 'self' https://fonts.gstatic.com data:; img-src 'self' data:;
connect-src 'self' https://api.relaisdesk.fr https://accounts.google.com/gsi/;
frame-src https://accounts.google.com/gsi/; object-src 'none'; base-uri 'self';
form-action 'self'; frame-ancestors 'none'
```

À tester (connexion Google, QR code 2FA, redirection Stripe) avant publication.

### 5. Durcissements mineurs — Info

- Service `relaisdesk-api` : `CapabilityBoundingSet` non restreint. Sans effet
  pratique (utilisateur non root, `NoNewPrivileges=yes`, `ProtectSystem=strict`),
  mais `CapabilityBoundingSet=` vide le rendrait explicite.
- `fail2ban` inactif : sans conséquence tant que SSH n'accepte que les clés.
- Portail technicien : l'option « rester connecté » conserve le jeton de
  session dans `localStorage` (jeton révocable et limité dans le temps, CSP
  stricte sur ce portail).
- `POST /api/v1/admin/password/setup` est public mais exige l'identifiant et la
  clé de la licence ADMIN, et la connexion qui suit exige la 2FA du compte.

## Protections vérifiées

- **Secrets** : aucun secret dans les fichiers suivis ni dans l'historique Git
  (clés Stripe, clés privées, jetons GitHub/Google/AWS) ; `.gitignore` couvre
  `.secrets/`, `*.env`, bases et sauvegardes ; aucun fichier sensible dans
  `relaisdesk/`.
- **Contrôle d'accès API** : routes d'administration toutes derrière `admin(...)`,
  espace client derrière `customerAuth`, portail technicien derrière son
  authentification ; objets désignés par un identifiant dans l'URL
  (interventions, codes, postes, jetons de parc, prestations, membres
  d'équipe) systématiquement rattachés au client ou à la licence appelante.
- **Authentification** : mots de passe bcrypt ; jetons de session, de
  connexion, de défi 2FA et d'administration stockés hachés ; connexion Google
  vérifiée (audience, émetteur, expiration, e-mail vérifié, domaines tiers
  refusés sans `hd`) ; limitation des tentatives sur toutes les routes
  d'authentification.
- **Adresse IP cliente** : seule nginx en local peut fournir `X-Real-IP`, qu'il
  écrase ; `X-Forwarded-For` et `CF-Connecting-IP` venant du client sont
  ignorés. L'API n'écoute que sur `127.0.0.1:8443`.
- **Webhooks Stripe** (paiements et Connect) : signature HMAC vérifiée en temps
  constant avec fenêtre anti-rejeu de 5 minutes, corps limité à 1 Mo.
- **Téléchargements** : liste blanche de noms, pas de chemin fourni par
  l'utilisateur. **CORS** : `*` limité aux routes publiques et aux
  téléchargements (jetons en en-tête, pas de cookies).
- **Injections** : requêtes SQL paramétrées ; le JSON inconnu est refusé.
  Site : toutes les valeurs venant des clients sont échappées (`escapeHtml`) ou
  insérées en texte (`textContent`) dans l'espace client, le portail technicien
  et l'administration.
- **En-têtes HTTP** publiés : HSTS partout, `nosniff`, `X-Frame-Options`,
  `Referrer-Policy`, `Permissions-Policy` ; API avec HSTS `includeSubDomains`.
- **Serveur** : SSH par clé uniquement, connexion root interdite, pare-feu
  limité à 22/80/443, RustDesk (21115-21119, 21116/udp) et WireGuard ; API
  exécutée par un utilisateur dédié, `ProtectSystem=strict`, `ProtectHome`,
  `PrivateTmp`, `NoNewPrivileges` ; configuration 640 et base 600.
- **Dépendances** : `govulncheck` sur les 8 modules Go dans la CI (vert le
  10/12) et sur les 4 exécutables déployés (aucune vulnérabilité) ;
  `cargo audit --deny unsound` vert sur le client et le serveur après la
  correction `serde_json` du 9/12, à l'exception datée du point 2.

## Limites

- Pas de test d'intrusion ni de test de charge ; pas de relecture complète du
  code des forks RustDesk ni de l'application technicien (Go/Fyne).
- La configuration OVH n'est connue que par les fichiers `.htaccess` et les
  en-têtes observés.
- Les paramètres réseau d'Oracle Cloud (listes de sécurité) n'ont pas été
  consultés ; le pare-feu de la machine suffit à la conclusion ci-dessus.
