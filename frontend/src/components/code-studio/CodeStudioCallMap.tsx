import './codeStudioNetwork.css'

export interface CallCard {
  id: string
  name: string
  detail: string
  title?: string
  select: () => void
  open: () => void
}

interface Props {
  root: CallCard
  incoming: CallCard[]
  outgoing: CallCard[]
  selected: string
}

export function CodeStudioCallMap({ root, incoming, outgoing, selected }: Props) {
  function lane(label: string, cards: CallCard[], focus = false) {
    return (
      <div className="cs-lane">
        <h4>{label}{!focus && ` · ${cards.length}`}</h4>
        {!cards.length && <small>None reported</small>}
        {cards.map(card => (
          <article key={card.id} data-kind={focus ? 'focus' : 'route'}>
            <button type="button" aria-pressed={selected === card.id} title={card.title}
              onClick={card.select} onDoubleClick={card.open}
              onKeyDown={event => {
                if (event.key === 'Enter') {
                  event.preventDefault()
                  card.open()
                }
              }}>
              {card.name}{!focus && card.id === root.id && ' ↻'}
            </button>
            <small>{card.detail}</small>
          </article>
        ))}
      </div>
    )
  }
  return (
    <div className="cs-call-map">
      <div className="cs-network" aria-label="Direct calls">
        {lane('Callers', incoming)}
        {lane('Function', [root], true)}
        {lane('Callees', outgoing)}
      </div>
    </div>
  )
}
