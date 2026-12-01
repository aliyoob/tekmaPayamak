# Handoff requests

Each session writes `docs/handoff/<session>.md` with:

- requests for changes in files it does not own (contracts, shared platform, another module);
- integration notes (what is ready, how to wire it, what is stubbed);
- open questions for the user or the PishgamRayan team.

The integrator (main session) reads these when merging branches.
