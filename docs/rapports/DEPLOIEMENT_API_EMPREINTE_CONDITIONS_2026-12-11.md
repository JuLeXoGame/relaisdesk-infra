# Déploiement API — empreinte des conditions de prestations — 11 décembre 2026 (heure de Paris)

## Problème

L'étape 1 « Accepter les conditions » restait en attente sur le site et dans
l'application, et « Enregistrer mon acceptation » n'envoyait rien (aucune
requête dans les journaux).

Cause : les API déployées le 10 décembre ont été compilées depuis une copie
Windows fraîche (`git worktree`) où `core.autocrlf` convertit le texte des
conditions en CRLF (44 retours chariot). L'empreinte embarquée devenait
`ff0f9857…` au lieu de `26ba3987…` :

- l'acceptation déjà enregistrée pour le compte (v2, `26ba3987…`, 5 octobre)
  n'était plus reconnue ;
- le site, qui épingle `26ba3987…`, refusait d'envoyer une nouvelle acceptation.

## Correctif (relaisdesk-infra#18, `dd171d3`)

- `servicelegal.Document` normalise CRLF → LF ; `PinnedHash` fixe l'empreinte
  acceptée ; test associé.
- `.gitattributes` impose LF aux textes juridiques (conditions de prestations,
  CGV et suppléments d'essai envoyés par e-mail, copie publiée).
- Vérifié sur une copie Windows fraîche : aucun CR, empreinte `26ba3987…`.

## Déploiement

- Exécutables compilés depuis `dd171d3` (Linux sans CGO, `-trimpath`), aucune
  vulnérabilité connue (`govulncheck`) :
  - api `a024af0a34b50a9a0be27f530a16934355c300b4df5d21f499c62aa514f6c10d`
  - relaisdesk-backup `97175b5fe2a1f297d8880db3c581b64006edebdd9d98b651988f4c93e8c5027d`
  - relaisdesk-dbcheck `d83f46677c6b57cc2fb052add2af73105664685919034f8da0404ae65e9e06b5`
  - relaisdesk-emailcheck `25649bd4c1616171d14da3c932a70320e22af07527ed59e99c432dd56cf75ce6`
- Script `scripts/deploy-api-terms-hash-20261211.sh` (même procédure), tâche
  systemd détachée : `DEPLOY_OK`.
- Retour arrière : `/opt/relaisdesk/deployments/api-terms-hash-20261211-QiEMtepw`.
- Contrôles : santé 200, processus actif = nouvel exécutable, zéro redémarrage
  automatique, aucun avertissement, données inchangées. Aucune donnée modifiée :
  l'acceptation existante redevient valable telle quelle.
