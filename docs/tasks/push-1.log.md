RANGE whole history (no upstream) 4e9f34e..32ce1d1
checks      make check 0, make test 0, make vuln 0
checks      compose up from scratch FAILED: Docker disk full (initdb: No space left on device); sample request not run
1 security  CHANGES_REQUESTED S1 S2 (MINOR S3 S4 S5 S6 S7; README R1 R4, R2=S1, R3=S2)
escalated   S1 and S2 touch decisions the user already made (endpoint work closed; streaming count declined); README is the user's file
checks      compose up from scratch 0 after the user freed the disk; sample 201 x3 then 422, balances 3674875/170075/1405050 -> 1024625/410225/3815150
decision    S1 fixed by an Origin check (spec 009); S2 not fixed, pushed as a known finding (user)
2 security  APPROVE on the fix range dff258f..a0d1ef9 (MINOR S11 S12)
checks      after the fix: make check 0, make test 0, make vuln 0, compose up 0, sample 201 x3, 403 for foreign Origin
