import { memo } from 'react'
import { Archive, BookOpen, Database, File, FileCode2, FileImage, FileText, Key, Lock, Scale, SquareTerminal, Workflow } from 'lucide-react'
import { BrandIcon } from '@/components/ui/BrandIcon'
import { GoGopherIcon } from './GoGopherIcon'
import { ManifestFileIcon } from './ManifestFileIcon'
import { resolveCodeStudioFileIcon } from './codeStudioFileIcons'
import jenkinsEmblem from './assets/jenkins.png'
import mavenIcon from './assets/maven.svg'
import ghostIcon from './assets/ghost.png'
import javaCup from './assets/java.svg'
import propertiesGear from './assets/properties.svg'
import prefsIcon from './assets/prefs.png'
import bpmnMark from './assets/bpmn.svg'
import bloodDrop from './assets/blood.svg'
import exeMask from './assets/exe.png'
import dmgIcon from './assets/dmg.png'

export { BrandIcon }

const GENERIC_ICONS = {
  text: FileText, pdf: FileText, image: FileImage, archive: Archive, lock: Lock,
  license: Scale, readme: BookOpen, code: FileCode2, key: Key, sql: Database, terminal: SquareTerminal, schema: Workflow, file: File,
} as const

/** Icona di un file in tutto Code Studio: gopher per i sorgenti Go, loghi reali, icone generiche. */
export const CodeStudioFileIcon = memo(function CodeStudioFileIcon({ name, relativePath, size = 14 }: { name: string; relativePath?: string; size?: number }) {
  const resolved = resolveCodeStudioFileIcon(name, relativePath)
  switch (resolved.kind) {
    case 'gopher':
      if (!resolved.test) return <GoGopherIcon size={size + 1} />
      // I test hanno lo stesso gopher con un segno verde: si distinguono a colpo d'occhio.
      return (
        <span className="relative inline-flex shrink-0" title="Go test file">
          <GoGopherIcon size={size + 1} />
          <span className="absolute -bottom-px -right-px h-[5px] w-[5px] rounded-full bg-success ring-1 ring-surface-0" aria-hidden="true" />
        </span>
      )
    case 'goModule': return <BrandIcon slug="go" size={size} dimmed={resolved.generated} />
    case 'brand': return <BrandIcon slug={resolved.slug} size={size} />
    case 'jenkins': return <img src={jenkinsEmblem} width={size + 1} height={size + 1} alt="Jenkins" draggable={false} className="shrink-0 object-contain" />
    case 'maven': return <img src={mavenIcon} width={size} height={size} alt="Maven" draggable={false} className="shrink-0 object-contain" />
    case 'manifest': return <ManifestFileIcon size={size} />
    case 'ghost': return <img src={ghostIcon} width={size} height={size} alt="Dotfile" draggable={false} className="shrink-0 object-contain" />
    case 'java': return <img src={javaCup} width={size} height={size} alt="Java" draggable={false} className="shrink-0 object-contain" />
    case 'prefs': return <img src={prefsIcon} width={size} height={size} alt="Preferences" draggable={false} className="shrink-0 object-contain" />
    case 'properties': return <img src={propertiesGear} width={size} height={size} alt="Properties" draggable={false} className="shrink-0 object-contain" />
    case 'blood': return <img src={bloodDrop} width={size} height={size} alt="Blood" draggable={false} className="shrink-0 object-contain" />
    case 'bpmn': return <img src={bpmnMark} width={size} height={size} alt="BPMN" draggable={false} className="shrink-0 object-contain" />
    // Disegno scuro a un colore solo: come maschera prende il colore del testo e si legge anche sui temi scuri.
    case 'exe': return <span role="img" aria-label="Windows executable" className="inline-block shrink-0 bg-text-2" style={{ width: size, height: size, mask: `url("${exeMask}") center / contain no-repeat` }} />
    case 'dmg': return <img src={dmgIcon} width={size} height={size} alt="macOS disk image" draggable={false} className="shrink-0 object-contain" />
    case 'generic': {
      const Icon = GENERIC_ICONS[resolved.icon]
      const tone = resolved.icon === 'pdf' ? 'text-danger' : resolved.icon === 'readme' ? 'text-accent' : resolved.icon === 'key' ? 'text-text-2' : 'text-text-4'
      return <Icon size={size} className={`shrink-0 ${tone}`} aria-hidden="true" />
    }
  }
})
