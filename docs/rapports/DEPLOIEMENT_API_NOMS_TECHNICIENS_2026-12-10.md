# Déploiement de l'API : noms des techniciens d'équipe — 10 décembre 2026

Déploiement terminé et vérifié sur Oracle (00:09 UTC). Version produit inchangée : **1.0.0**.
OVH (espace client web) reste à mettre à jour par l'exploitant, **après** ce déploiement.

## Motif

L'administrateur d'une équipe ne voyait que l'adresse e-mail de ses techniciens.
Il peut désormais leur donner un prénom et un nom (commit `8991061`).

- Colonnes `team_members.first_name` et `last_name`, vides par défaut.
- `POST /api/v1/customer/team/invitations` accepte `first_name` / `last_name`.
- `PUT /api/v1/customer/team/members/{id}` les accepte en option ; absents, le
  nom est conservé (l'application technicien, qui ne les envoie pas, continue de
  fonctionner).
- Nom nettoyé (espaces), 80 caractères maximum, caractères de contrôle et de
  format refusés (HTTP 400). Simple libellé de l'administrateur : il n'accorde
  aucun droit.

**Ordre de mise en ligne :** l'API refuse les champs JSON inconnus. Le site
modifié envoie `first_name`/`last_name` : il ne doit être publié sur OVH
qu'après ce déploiement, sinon invitations et modifications échouent.

## Exécutables déployés

Go 1.27.4, Linux amd64, sans CGO, `-trimpath -mod=readonly -ldflags='-s -w'`,
depuis une copie propre du commit `8991061` (`vcs.modified=false`).
`govulncheck -mode=binary` : aucune vulnérabilité.

| Exécutable | SHA-256 |
| --- | --- |
| api | `b2c6f417e422228546049343ac9cdb9e24e0b96f956ba98b2a0c3355a92fbbdc` |
| relaisdesk-backup | `8a747cc06938792f554772322cb296d93b2b28cb654d73cc729e36bd3ccbbce8` |
| relaisdesk-dbcheck | `8007417d9d1af3b3365394cc94d41c2c9732e4b493a648d87d4153ea3a6ac56b` |
| relaisdesk-emailcheck | `29e9b12fe46adfbb235c10d55b70a0fadc13a4099b75881e1d26e19b1eed177c` |

Exécutable remplacé : api `8748c006d500c82d90de29a72731ea31785eb0980503f1f27e2a268a30cbad6f`
(déploiement du 9 décembre).

## Procédure

Script `scripts/deploy-followup-api-20261210.sh`, identique à celui du
9 décembre aux chemins datés près. Résultat : `PREFLIGHT_OK`, `DEPLOY_OK`, code
de sortie zéro. Données métier identiques avant et après (1 licence, 2 postes,
2 commandes, 2 comptes : les 5 comptes de test ont été supprimés le
9 décembre au soir, sauvegarde dans
`/opt/relaisdesk/deployments/cleanup-test-accounts-20261210/`). `NRestarts=0`.

Retour arrière privé : `/opt/relaisdesk/deployments/followup-api-20261210-bLaEpvZv`.
Les nouvelles colonnes sont ignorées par l'ancien exécutable ; ne pas restaurer la base.

## Contrôles après bascule

- Colonnes `first_name` et `last_name` présentes ; 1 membre d'équipe, sans nom.
- Aucun avertissement dans le journal de l'API.
- Santé 200 (les deux domaines) ; routes d'équipe 401 sans session.

## Reste à faire

- Transférer sur OVH, dans `relaisdesk/client/` : `index.html`, `app.js`,
  `teams.js`, `services.js`, `styles.css`.
- Renseigner le nom du technicien existant avec « Modifier ».
- Application technicien : afficher les noms (non fait).
