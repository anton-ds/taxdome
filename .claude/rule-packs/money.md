# Pack: money

Use when: the system stores or moves money, or any other balance that must not
be lost or invented.

## Rules

- M-1. Amounts are integers in the smallest unit (cents). Never floating point,
  in code or in the database.
- M-2. Parse decimal strings by hand: digits, an optional dot, a fixed maximum
  of decimals. Reject signs, exponents, spaces and empty strings.
- M-3. Check for overflow when converting to the smallest unit and when summing.
- M-4. Reject zero and negative amounts at the boundary, unless the feature
  explicitly needs them.
- M-5. A transfer debits and credits in one atomic operation. It all happens or
  none of it does.
- M-6. Decide "are there enough funds" on the value read under the lock, never
  on a value read earlier.
- M-7. Every movement of money leaves a row that says who paid whom, how much
  and when.

## Invariants

- M-I1. No balance goes below its allowed minimum.
- M-I2. The sum of all balances changes only by money that entered or left the
  system. A transfer inside the system does not change it.
- M-I3. A rejected operation changes no data.
