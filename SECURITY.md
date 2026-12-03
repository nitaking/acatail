# Security policy

## Supported versions

Security fixes are released for the latest version only. Run `acatail --version` to check yours, and upgrade with the command acatail prints when a newer release is out.

## Reporting a vulnerability

Report vulnerabilities privately through [GitHub's private vulnerability reporting](https://github.com/nitaking/azlogtail/security/advisories/new). Please don't open a public issue.

Include the acatail version, your OS, and the steps to reproduce.

## Verifying a release

Each release archive has a build provenance attestation. To check that an archive was built by this repository's release workflow:

```sh
gh attestation verify acatail_darwin_arm64.tar.gz --repo nitaking/acatail
```
