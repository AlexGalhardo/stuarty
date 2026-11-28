// Package videoanalysis is the pure part of the video analysis of epic 115 (SDD-004 §3.19): the artifact that a
// video_analysis job stores, its validation, and the rules that turn it into the correction of a shaky clip, the
// keyframes of an item that follows an object, and lift, gamma and gain (auto colour). It does no I/O: the pixels are read by
// engine/analysis and the commands in core/command call this package.
package videoanalysis
