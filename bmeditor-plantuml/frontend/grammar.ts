import { LanguageSupport, StreamLanguage, type StreamParser } from '@codemirror/language'

// PlantUML highlighting: @startuml and its kin, the preprocessor's !
// lines, the words that start an element or set up the diagram, arrows,
// strings, colours, stereotypes and comments (' to the line's end, and /' '/).

const words = new Set(
  (
    'actor agent artifact boundary card class cloud collections component control database diamond entity enum ' +
    'file folder frame hexagon interface label node object package participant person queue rectangle stack ' +
    'state storage usecase abstract annotation circle protocol struct exception metaclass json map ' +
    'as of on is if else elseif endif while endwhile repeat fork again end note left right top bottom over ' +
    'activate deactivate destroy create return alt opt loop par break critical group box ref autonumber ' +
    'title header footer legend endlegend caption skinparam hide show remove together namespace ' +
    'start stop kill detach partition split newpage skin scale direction allowmixing'
  ).split(' '),
)

interface State {
  comment: boolean
}

const parser: StreamParser<State> = {
  name: 'plantuml',
  startState: () => ({ comment: false }),
  token(stream, state) {
    if (state.comment) {
      if (stream.skipTo("'/")) {
        stream.pos += 2
        state.comment = false
      } else stream.skipToEnd()
      return 'comment'
    }
    if (stream.eatSpace()) return null
    if (stream.match("/'")) {
      state.comment = true
      return 'comment'
    }
    if (stream.peek() === "'") {
      stream.skipToEnd()
      return 'comment'
    }
    if (stream.sol() && stream.match(/^@(start|end)\w+/)) return 'meta'
    if (stream.match(/^![a-z_]+/i)) return 'keyword'
    if (stream.match(/^"([^"\\]|\\.)*"?/)) return 'string'
    if (stream.match(/^<<[^>]*>>/)) return 'typeName'
    if (stream.match(/^#[0-9a-f]{3,8}\b/i) || stream.match(/^#[a-z]+/i)) return 'atom'
    if (stream.match(/^\$[\w]+/)) return 'variableName'
    // Arrows: -> --> <- ..> -|> o-- *-- -[#red]-> and the rest.
    if (stream.match(/^[<o*#x}]?[-.=]+(\[[^\]]*\])?[-.=]*[>o*#x{|\\/]*/) || stream.match(/^<\|?[-.]+/)) return 'operator'
    if (stream.match(/^[A-Za-z_][\w]*/)) return words.has(stream.current().toLowerCase()) ? 'keyword' : null
    if (stream.match(/^\d+(\.\d+)?/)) return 'number'
    stream.next()
    return null
  },
  languageData: { commentTokens: { line: "'", block: { open: "/'", close: "'/" } } },
}

export const plantuml = new LanguageSupport(StreamLanguage.define(parser))
