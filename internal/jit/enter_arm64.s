//go:build darwin || linux

#include "textflag.h"

// func enter(c *context)
//
// The generated code has a stack of its own, because the one of a goroutine is
// small, and Go could not examine or move it with frames that it does not know.
// While it is executed, no Go code runs on this thread, except signal handlers,
// which have another stack. The code finds the way back in the context.
TEXT ·enter(SB), NOSPLIT, $16-8
	MOVD c+0(FP), R26
	MOVD R29, 24(R26)
	MOVD RSP, R16
	MOVD R16, 8(R26)
	MOVD 16(R26), R16
	MOVD 0(R26), R17
	MOVD R16, RSP
	CALL (R17)
	MOVD 24(R26), R29
	RET

// func synchronize(start, end uintptr)
//
// The processor reads instructions through a cache of its own, which does not see
// by itself that the memory has changed.
TEXT ·synchronize(SB), NOSPLIT, $0-16
	MOVD start+0(FP), R0
	MOVD end+8(FP), R1
	MOVD R0, R2
clean:
	WORD $0xd50b7b22 // DC CVAU, R2
	ADD  $16, R2
	CMP  R1, R2
	BLO  clean
	WORD $0xd5033b9f // DSB ISH
	MOVD R0, R2
invalidate:
	WORD $0xd50b7522 // IC IVAU, R2
	ADD  $16, R2
	CMP  R1, R2
	BLO  invalidate
	WORD $0xd5033b9f // DSB ISH
	WORD $0xd5033fdf // ISB
	RET
