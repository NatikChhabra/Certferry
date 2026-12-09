# Security policy

certferry is early software (pre v0.1). Do not run it against production systems you are not allowed to test.

## Reporting a problem

Please report security issues privately through GitHub: Security tab, "Report a vulnerability". Do not open a public issue.

We aim to answer within 3 working days and to ship a fix or a clear plan within 30 days. Credit is given in the release notes unless you ask otherwise.

## Scope

In scope: the `certferry` binary, its connectors and anything that could leak private keys, secrets or let someone deploy a certificate they should not.

Design rule: private keys never leave the network they were created in. A finding that breaks that rule is treated as critical.
