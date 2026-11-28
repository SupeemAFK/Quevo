# Lab 7 evidence image index

These files support [the Lab 7 maintenance report](../operator-ticket-handoff.md). Captures are grouped by evidence ID and linked to the source GitHub record or CI artifact. The two `*-print.png` files are crops of the retained `*-full.png` viewport captures; no text or status was altered. The storyboard is an assembled index, not an additional original screenshot.

| Evidence ID | File | Source and observed result |
| --- | --- | --- |
| A-02a | `L7-A02-PR91-contract-review-full.png` and `L7-A02-PR91-contract-review-print.png` | [PR #91](https://github.com/SupeemAFK/Quevo/pull/91), captured 29 Nov 2026, 02:48 ICT. Shows the contract-only review, Peeranat’s approval and “Keep this plan” comment. The print copy removes blank viewport margin only. |
| B-05a | `L7-B05-PR94-implementation-review-full.png` | [PR #94](https://github.com/SupeemAFK/Quevo/pull/94), captured 29 Nov 2026, 02:47 ICT. Shows merge to `staging`, reviewer status and 23 changed files. |
| B-07.0 | `L7-B07-storyboard.jpg` | Contact sheet assembled from the six Playwright screenshots below for quick orientation. |
| B-07a | `L7-B01-customer-ticket-waiting.png` | [Playwright run 46146702527, artifact 15264051637](https://github.com/SupeemAFK/Quevo/actions/runs/46146702527/artifacts/15264051637). Customer sees synthetic ticket 5 in WAITING state. |
| B-07b | `L7-B02-assigned-operator-active-ticket.png` | Same CI artifact. Assigned operator sees ticket 5 and the transfer action. |
| B-07c | `L7-B03-transfer-dialog-eligible-operator.png` | Same CI artifact. Transfer dialog offers an eligible same-service operator. |
| B-07d | `L7-B04-former-assignee-no-longer-has-ticket.png` | Same CI artifact. Former assignee no longer sees the transferred ticket. |
| B-07e | `L7-B05-recipient-operator-inherits-ticket.png` | Same CI artifact. Recipient sees the active ticket and allowed next action; focus returns to the queue. |
| B-07f | `L7-B06-recipient-completes-ticket.png` | Same CI artifact. Recipient completes the handed-off ticket. |
| B-09a | `L7-B09-PR99-review-and-merge-full.png` and `L7-B09-PR99-review-and-merge-print.png` | [PR #99](https://github.com/SupeemAFK/Quevo/pull/99), captured 29 Nov 2026, 02:51 ICT. Shows reviewer approval and staging merge. The print copy removes blank viewport margin only. The screenshot’s old PR description says 30 pages; it is historical. The current standalone PDF is 37 pages. The review nits are transcribed and addressed in the report follow-up. |
| B-09b | `L7-B09-UAT-deployment-full.png` | [UAT workflow run 46181430761](https://github.com/SupeemAFK/Quevo/actions/runs/46181430761), captured 29 Nov 2026, 02:51 ICT. Both jobs succeeded in 6m49s. The non-blocking Node.js deprecation warnings are visible and disclosed. |

## SHA-256 checksums

Checksums identify the exact image files in this evidence set. The report-crop checksums differ from the preserved full captures because the crop removes blank page margin for print legibility.

| File | SHA-256 |
| --- | --- |
| `L7-A02-PR91-contract-review-full.png` | `c4a2a2edb894b12d37279b22a4cd1e81522b391dd12dcfcdb532fc2957f3ac55` |
| `L7-A02-PR91-contract-review-print.png` | `2e4d01a1d385f12e020aa2400245eb7fc28201f93b6c86335099379e8568e82c` |
| `L7-B01-customer-ticket-waiting.png` | `77bf8b15fe7a509fce33311ce426ba51ac869b79170f52d81736e0d4ca013b4d` |
| `L7-B02-assigned-operator-active-ticket.png` | `8b66bcff52673470fa1a5e0ee6dedafb94a7e1aff0be573e732423ec09d98ed9` |
| `L7-B03-transfer-dialog-eligible-operator.png` | `b4955ae3abc293951c679ffeae2b8100bdc078256d69691df17722580e6d85bd` |
| `L7-B04-former-assignee-no-longer-has-ticket.png` | `802a64b8a4d117cd9f50da9641134479539850c524fb1b61ba4a3633dc4fe11e` |
| `L7-B05-PR94-implementation-review-full.png` | `22379dea931ae9740db40fe14ff74c4780f7ecc520d2c362310a034e1469e67d` |
| `L7-B05-recipient-operator-inherits-ticket.png` | `d5ff43424c643f45d1ddbd272ca299c7853bcc3eaf2691dea9800d2ae488423f` |
| `L7-B06-recipient-completes-ticket.png` | `f594f7cf670999d62f375edb6c42c472ea5716feee62064fa4525d4b8cb448ed` |
| `L7-B07-storyboard.jpg` | `16ba67364a9edf1ae5626dcbc91fa9d17c0fc0e44e2aecbc1e7908ee1201a50e` |
| `L7-B09-PR99-review-and-merge-full.png` | `e0326129a96dd0f7f5ed8e346a0bab6e5b31f4123883a7e5dde0210e0487605c` |
| `L7-B09-PR99-review-and-merge-print.png` | `33682e86eb3120a366594bf85c85658d088e434baae15246b1faf0fe7e1d054b` |
| `L7-B09-UAT-deployment-full.png` | `0c0e6a4ab9cd36fade6c30b0e63344173b65706b14720b630886cbb21af8e8df` |
