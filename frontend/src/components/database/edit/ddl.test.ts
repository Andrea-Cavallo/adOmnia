import { describe, expect, it } from 'vitest'
import { ddlFor } from './ddl'

const people = { table: 'people' }

describe('ddlFor', () => {
  it('adds a column with the dialect keyword and quoting', () => {
    const change = { kind: 'addColumn' as const, column: 'age', type: 'INTEGER', nullable: false, default: '0' }
    expect(ddlFor('postgres', { schema: 'public', table: 'people' }, change)).toBe('ALTER TABLE "public"."people" ADD COLUMN "age" INTEGER DEFAULT 0 NOT NULL')
    expect(ddlFor('sqlserver', { schema: 'dbo', table: 'people' }, change)).toBe('ALTER TABLE [dbo].[people] ADD [age] INTEGER DEFAULT 0 NOT NULL')
    expect(ddlFor('mysql', people, change)).toBe('ALTER TABLE `people` ADD COLUMN `age` INTEGER DEFAULT 0 NOT NULL')
  })

  it('changes types and nullability the way each engine wants', () => {
    expect(ddlFor('postgres', people, { kind: 'alterType', column: 'age', type: 'BIGINT', nullable: true })).toBe('ALTER TABLE "people" ALTER COLUMN "age" TYPE BIGINT')
    expect(ddlFor('oracle', people, { kind: 'alterType', column: 'AGE', type: 'NUMBER(10)', nullable: true })).toBe('ALTER TABLE "people" MODIFY ("AGE" NUMBER(10))')
    expect(ddlFor('mysql', people, { kind: 'setNullable', column: 'age', type: 'int', nullable: false })).toBe('ALTER TABLE `people` MODIFY COLUMN `age` int NOT NULL')
    expect(ddlFor('postgres', people, { kind: 'setNullable', column: 'age', type: 'int', nullable: true })).toBe('ALTER TABLE "people" ALTER COLUMN "age" DROP NOT NULL')
    expect(() => ddlFor('sqlite', people, { kind: 'alterType', column: 'age', type: 'TEXT', nullable: true })).toThrow(/SQLite/)
  })

  it('renames, indexes and constrains', () => {
    expect(ddlFor('sqlserver', { schema: 'dbo', table: 'people' }, { kind: 'renameColumn', column: 'nm', to: 'name' })).toBe("EXEC sp_rename 'dbo.people.nm', 'name', 'COLUMN'")
    expect(ddlFor('mysql', people, { kind: 'dropIndex', name: 'ix' })).toBe('DROP INDEX `ix` ON `people`')
    expect(ddlFor('sqlite', people, { kind: 'createIndex', name: 'ix', columns: ['a', 'b'], unique: true })).toBe('CREATE UNIQUE INDEX "ix" ON "people" ("a", "b")')
    expect(ddlFor('postgres', people, { kind: 'addConstraint', name: 'fk', constraint: 'foreign', columns: ['team_id'], refTable: 'teams', refColumns: ['id'] }))
      .toBe('ALTER TABLE "people" ADD CONSTRAINT "fk" FOREIGN KEY ("team_id") REFERENCES "teams" ("id")')
    expect(ddlFor('oracle', people, { kind: 'setDefault', column: 'A' })).toBe('ALTER TABLE "people" MODIFY ("A" DEFAULT NULL)')
  })
})
