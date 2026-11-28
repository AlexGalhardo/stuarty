// Package audio is the third kind of document of Stuarty, a mix of tracks of clips with effect chains,
// envelopes, markers and a loudness target (SDD-026, ADR-0038): its types, its catalogue of commands, the batch
// machinery with undo, and its lint. It is pure: no I/O, no clock, no randomness; everything a command needs
// from outside comes in an Env. Time is whole samples of the document rate, so no edit drifts.
package audio
