Family Budget — Development Instructions

Project objective

Develop a single-user Family Budget web application using Go and SQLite, deployed in a Debian LXC container on Proxmox.

Authoritative documentation

* docs/family_budget_master_v2_1.md
* docs/family_budget_roadmap_v2_1.md
* docs/family_budget_stage1_v2_1.md

Current development scope

Only Stage 1 is authorised for implementation.

Do not implement features from Stages 2–6 without explicit approval.

Where the master specification describes future functionality, the current stage specification determines implementation scope.

Development rules

* Use Go and SQLite.
* Store monetary amounts as integer cents.
* Use AUD and Australian date formatting.
* Use versioned database migrations.
* Preserve financial integrity and audit history.
* Do not silently change financial calculation rules.
* Raise specification ambiguities before implementing them.
* Write automated tests for financial calculations.
* Maintain separate TEST and LIVE environments.
* Never use live financial data for automated testing.
* Never reset or delete the live database.
* Do not commit databases, credentials or financial records to Git.

Release requirements

* Run automated tests before requesting acceptance.
* Deploy new versions to TEST first.
* Complete manual user acceptance testing.
* Obtain explicit user approval before deploying to LIVE.
* Back up the live database before applying migrations or updates.

Working practices

* Make small, reviewable changes.
* Explain significant architectural decisions.
* Keep documentation consistent with implementation.
* Do not introduce unnecessary dependencies.
* Do not expand the agreed development scope.
* Report unresolved issues and failed tests.