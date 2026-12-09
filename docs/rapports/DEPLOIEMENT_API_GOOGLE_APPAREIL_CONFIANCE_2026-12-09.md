# Déploiement de l'API : appareil de confiance pour la connexion Google — 9 décembre 2026

Déploiement terminé et vérifié sur Oracle. Version produit inchangée : **1.0.0**.
OVH (espace client web) reste à mettre à jour par l'exploitant.

## Motif

Depuis l'audit du 2 décembre (`3b4e59b`), une connexion Google demande toujours
le code 2FA, même depuis un appareil de confiance. Chaque compte peut désormais
choisir de ne plus le demander dans ce cas (PR relaisdesk-infra#5, `640caa7`).

- Option par compte `customer_accounts.google_trusted_device`, **désactivée par
  défaut**. L'activer exige un code d'authentification ou de secours ; la
  désactiver ne demande rien ; désactiver la 2FA la remet à zéro.
- Jamais honorée pour un compte lié à une licence ADMIN.
- Le code par e-mail reste indisponible après Google (même boîte).
- Route `POST /api/v1/customer/2fa/google-trusted-device` ; `/2fa/status`
  renvoie `google_trusted_device` ; la connexion Google client accepte
  `device_token`.

## Exécutables déployés

Go 1.27.4 (comme la version en place), Linux amd64, sans CGO, `-trimpath
-mod=readonly -ldflags='-s -w'`, depuis une copie propre de `main`
(`vcs.revision=640caa7`, `vcs.modified=false`). `govulncheck -mode=binary` :
aucune vulnérabilité sur les quatre exécutables.

| Exécutable | SHA-256 |
| --- | --- |
| api | `8748c006d500c82d90de29a72731ea31785eb0980503f1f27e2a268a30cbad6f` |
| relaisdesk-backup | `e26cca62d56efa7851cb84b083fd2c6b99324f3896a948e98d65eb0353296e6d` |
| relaisdesk-dbcheck | `6e90393b0707eaf9db39975bb2c806c2cba6209d653fd810f51e1ae0444f483f` |
| relaisdesk-emailcheck | `8ee6a12235d3e10aafa93edb0f3df0e18545c5c174c1bce14776c3d5cad44cf4` |

Exécutable remplacé : api `1784598212aabd68f9d4ffa7cf95870cc09d2c9d743336672ff632cf4ad6ea3b`
(déploiement du 2 décembre). Ses informations de compilation montrent Go 1.27.4,
sans `-ldflags`, depuis un arbre modifié non commité (`vcs.revision=4f84c8e`,
`vcs.modified=true`) : il n'était pas reproductible à l'identique.

## Procédure

Script `scripts/deploy-followup-api-20261209.sh`, identique à celui du
17 novembre aux chemins datés près : contrôle des empreintes, essai de la
migration sur une copie de la base (`PREFLIGHT_OK`), sauvegarde cohérente,
bascule atomique des quatre exécutables, contrôles (santé, intégrité SQLite,
empreinte du processus, tarifs et essais publics inchangés, configuration,
téléchargements, WireGuard et conteneurs hbbs/hbbr intacts).

Résultat : `DEPLOY_OK`, code de sortie zéro. Données métier identiques avant et
après (1 licence, 2 postes, 2 commandes, 7 comptes). `NRestarts=0`.

Retour arrière privé : `/opt/relaisdesk/deployments/followup-api-20261209-BM95uLvp`
(exécutables précédents et sauvegarde de la base d'avant bascule). La nouvelle
colonne est ignorée par l'ancien exécutable ; ne pas restaurer la base.

## Contrôles après bascule

- Colonne présente sur les 7 comptes, option à 0 partout.
- Aucun avertissement dans le journal de l'API.
- Santé 200 (les deux domaines) ; `/api/v1/customer/2fa/status` et la nouvelle
  route répondent 401 sans session (route bien présente) ; `/api/heartbeat` 204.

## Reste à faire

- Transférer sur OVH `relaisdesk/client/app.js` et `relaisdesk/client/index.html`
  (case dans l'espace client, envoi du jeton d'appareil à la connexion Google).
- Reconstruire l'application technicien pour la case dans ses réglages 2FA ;
  l'espace web suffit pour régler l'option en attendant.
