// Package savetransfer exports and restores local account progress from SQLite.
//
// # Portable archives
//
// POST /api/v5/save_export_archive returns a ZIP attachment and its SHA-256 in
// X-Save-SHA256. POST /api/v5/save_import_archive accepts the ZIP as its body
// with Content-Type application/zip and an optional X-Save-SHA256 header. Both
// routes are enabled by single-player mode and require a direct loopback
// connection and an explicit uuid header.
// The import response is plain JSON with the restored account and the name of
// its preimport backup.
//
//	curl -f -X POST -H 'uuid: SOURCE' http://127.0.0.1:8080/api/v5/save_export_archive -o save.zip
//	curl -f -H 'uuid: DESTINATION' -H 'Content-Type: application/zip' --data-binary @save.zip \
//	    http://127.0.0.1:8080/api/v5/save_import_archive
//
// The destination uuid selects the local account, creating it if needed. The
// source account ID is used only to validate archive consistency. Occupied
// destination slots retain their local user IDs. An incoming role for an empty
// slot receives a new local user ID. Restore rewrites the owner userid in the
// role document and remaps the corresponding wallet and mailbox rows. The
// imported save uses the same role key as subsequent client uploads. Local
// CID, channel, platform, login metadata and existing role UUIDs are assigned
// or retained by the destination.
//
// The ff-go-save v3 ZIP includes manifest.json, account/account.json,
// account/progress.json and roles/<roleId>/save.json for each occupied slot.
// It captures role documents and their gameplay namespaces, slot entitlement
// and active slot, role names and creation times, wallet balances, mailboxes,
// mailbox claim receipts and pending or delivered mailbox notices. The scope
// covers the account wallet and the wallets and mail of roles in saved slots.
// Notice imports retain the first local payload for a notice key and preserve
// delivery if either side has already recorded it.
//
// Account bindings, verification data, protocol keys, general wallet history,
// external payment events, quarantine, and independent state in other modules
// are installation-local. Transfer removes embedded primeryKey and the known
// identity verification and session fields from archived role documents.
// Restores keep the matching user's existing local identity fields. Mail claim
// receipts use keys reconstructed from the destination account and role.
//
// ZIP parsing bounds the request to 96 MiB, each data member to 16 MiB, the
// combined data to 64 MiB and each manifest to 1 MiB. It checks member paths,
// sizes, checksums, owner references and versioned schemas before restore.
// An independently obtained X-Save-SHA256 value confirms the whole ZIP.
// One SQLite transaction captures the preimport snapshot and restores the
// destination. If a write fails, the database rolls back and the preimport
// file is kept for recovery.
//
// # Named backups
//
// The original save_export, save_import_list, save_import and save_delete
// endpoints still use the existing business envelope and account-local backup
// directory. save_export includes the base64 archive and manifest, and
// save_import accepts an exact name and optional sha256. Named restore accepts
// both ff-go-save v3 and existing fzjh-save-export v2 archives for the same
// account. A v2 restore updates the slots and save documents while retaining
// independent gameplay tables. An automatic v3 preimport backup can also
// restore a destination that originally had empty slots.
package savetransfer
