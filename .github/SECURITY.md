# Security

## Reporting a vulnerability

Report a security problem privately: on GitHub, open the repository's **Security** tab and choose **Report a
vulnerability**.

Say what an attacker can do, how to reproduce it, and which version you ran (a release tag or a commit). The
maintainer replies, agrees on a fix with you, and publishes an advisory with the fixed release. It credits you unless
you ask otherwise.

The latest release and `main` get security fixes.

## What matters most

duxt may run as root on folders that other users can write to. Report any of these:

- a file name, link or exclude pattern that makes it run a command, or write or open anything outside what it measures;
- anything that makes `duxt delete`, or the same on the screen, delete what is outside of the folders it listed, or
  delete without the `yes`;
- a name that sends control codes to the terminal;
- a folder that makes it hang, crash or run out of memory;
- a file that makes a size too small while duxt reports it as exact.

duxt only reads the files it measures, and makes no network connection. Nothing but `duxt delete` and the key `c` of the
screen deletes, and `duxt browse --read-only` is without that key. [Internals](../docs/internals.md#deleting) has what
keeps a deletion in its folder.
