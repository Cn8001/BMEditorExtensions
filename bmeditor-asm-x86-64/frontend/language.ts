import { StreamLanguage, type StreamParser } from '@codemirror/language'
import { gas } from '@codemirror/legacy-modes/mode/gas'
import type { Extension } from '@codemirror/state'

interface State {
  statementStart: boolean
}

const instructions = new Set(
  (
    'aaa aad aam aas adc add and call cbw cdq cdqe clc cld cli cmc cmp cmpsb cmpsd cmpsq cmpsw ' +
      'cmovb cmovbe cmovl cmovle cmovnb cmovne cmovng cmovnl cmovno cmovns cmovnz cmovo cmovp cmovs ' +
      'cqo cwd cwde daa das dec div enter hlt idiv imul inc int int3 iret ja jae jb jbe jc jcxz jecxz jg jge jl jle ' +
      'jmp jne jno jnp jns jnz jo jp js jz lahf lea leave lodsb lodsd lodsq lodsw loop loope loopne ' +
      'mov movabs movaps movd movdqa movdqu movq movsb movsd movsq movss movsw movsx movsxd movzx ' +
      'mul neg nop not or out pop popa popad popfq push pusha pushad pushfq rcl rcr rep repe repne ' +
      'ret retf rol ror sahf sal sar sbb scasb scasd scasq scasw setb setbe setl setle setne setno setnp sets setz ' +
      'shl shld shr shrd stc std sti stosb stosd stosq stosw sub syscall test xchg xor ' +
      'addps addss addsd andps andpd bsf bsr bswap bt btc btr bts divps divss divsd emms maxps minps ' +
      'movups movdqu movhlps movlhps movmskps movntdq movntps mulps mulss mulsd orps packssdw ' +
      'paddb paddd paddq paddw pand pandn pcmpgtb pcmpgtd pcmpgtw pmaddwd pmulhw pmullw por ' +
      'pslld psllq psllw psrad psraw psrld psrlq psrlw psubb psubd psubq psubw punpckhbw punpckhdq ' +
      'punpckhwd punpcklbw punpckldq punpcklwd pxor shufps sqrtps sqrtss sqrtsd subps subss subsd ' +
      'ucomiss ucomisd xorpd xorps'
  ).split(/\s+/),
)

const directives = new Set(
  (
    'align ascii asciz byte comm data double end endif endm endr equ extern file fill global globl hidden ' +
      'include int lcomm long macro p2align popsection previous pushsection quad section set size space ' +
      'string text type value word zero'
  ).split(/\s+/),
)

const registers = new Set(
  (
    'al ah ax eax rax bl bh bx ebx rbx cl ch cx ecx rcx dl dh dx edx rdx sil si esi rsi dil di edi rdi ' +
      'bpl bp ebp rbp spl sp esp rsp ip eip rip cs ds es fs gs ss flags eflags rflags ' +
      'r8 r8b r8w r8d r9 r9b r9w r9d r10 r10b r10w r10d r11 r11b r11w r11d r12 r12b r12w r12d r13 r13b r13w r13d r14 r14b r14w r14d r15 r15b r15w r15d ' +
      'xmm0 xmm1 xmm2 xmm3 xmm4 xmm5 xmm6 xmm7 xmm8 xmm9 xmm10 xmm11 xmm12 xmm13 xmm14 xmm15 ' +
      'ymm0 ymm1 ymm2 ymm3 ymm4 ymm5 ymm6 ymm7 ymm8 ymm9 ymm10 ymm11 ymm12 ymm13 ymm14 ymm15 ' +
      'zmm0 zmm1 zmm2 zmm3 zmm4 zmm5 zmm6 zmm7 zmm8 zmm9 zmm10 zmm11 zmm12 zmm13 zmm14 zmm15 ' +
      'mm0 mm1 mm2 mm3 mm4 mm5 mm6 mm7 st st0 st1 st2 st3 st4 st5 st6 st7'
  ).split(/\s+/),
)

const nasmParser: StreamParser<State> = {
  name: 'nasm',
  startState: () => ({ statementStart: true }),
  copyState: (state) => ({ ...state }),
  token(stream, state) {
    if (stream.sol()) state.statementStart = true
    if (stream.eatSpace()) return null

    if (stream.match(/^(?:;|\/\/).*$/)) return 'comment'
    if (stream.match(/^#\s*(?:include|define|undef|if|ifdef|ifndef|elif|else|endif|error|pragma)\b/)) {
      state.statementStart = false
      return 'meta'
    }
    if (stream.match(/^#.*$/)) return 'comment'
    if (stream.match(/^%(?:include|define|undef|macro|endmacro|ifn?def|if|elif|else|endif|assign|rep|endrep)\b/i)) {
      state.statementStart = false
      return 'meta'
    }

    if (stream.match(/^[A-Za-z_.$?@][\w.$?@]*:/)) {
      state.statementStart = true
      return 'labelName'
    }
    if (stream.match(/^(?:\.|%)[A-Za-z_]\w*/)) {
      state.statementStart = false
      return 'meta'
    }
    if (stream.match(/^"(?:\\.|[^"\\])*"?/) || stream.match(/^'(?:\\.|[^'\\])*'?/)) {
      state.statementStart = false
      return 'string'
    }
    if (stream.match(/^\$?(?:0x[\da-f]+|0b[01]+|0[0-7]+|[\da-f]+h|\d+)(?![\w])/i)) {
      state.statementStart = false
      return 'number'
    }
    const matchedWord = stream.match(/^(?:%?[a-z][\w]*)(?=\s|$)/i)
    if (matchedWord) {
      const word = matchedWord[0].toLowerCase()
      if (registers.has(word.replace(/^%/, ''))) {
        state.statementStart = false
        return 'typeName'
      }
      if (state.statementStart && instructions.has(word)) {
        state.statementStart = false
        return 'keyword'
      }
      if (directives.has(word)) {
        state.statementStart = false
        return 'meta'
      }
      state.statementStart = false
      return word.startsWith('%') ? 'meta' : 'variableName'
    }

    const ch = stream.next() ?? ''
    if (/[()[\]{}]/.test(ch)) return 'bracket'
    if (/[,.:]/.test(ch)) return 'punctuation'
    if (/[$%#+\-*/&|^~!<>=]/.test(ch)) return 'operator'
    return null
  },
  languageData: {
    closeBrackets: { brackets: ['(', '[', '{', '"', "'"] },
  },
}

const gasSupport = StreamLanguage.define(gas)
const nasmSupport = StreamLanguage.define(nasmParser)

export const assembly: { id: string; support: (tab: { path: string }) => Extension } = {
  id: 'asm',
  support: (tab) => (/\.[sS]$/.test(tab.path) ? gasSupport : nasmSupport),
}
