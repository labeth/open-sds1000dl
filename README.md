# open-sds1000dl

Open firmware for the Siglent SDS1000DL+ oscilloscopes (SDS1022DL+ to SDS1202DL+), built on
[open-dso-core](https://github.com/labeth/open-dso-core) as a member of the
[open-dso](https://github.com/labeth/open-dso) family. Its closest relative is
[open-sds1000cml](https://github.com/labeth/open-sds1000cml): the DL+ board is the CML+ board with
two of its five converters, no external SRAM and a vendor application that has no USB start hook
before version 6.02.01.10R2.

**Stage: specification.** There is no code yet, and nothing has run on a DL+. `specs/` holds the
specifications the board-support package is written from, as differences from the open-sds1000cml
specs; [`specs/14-bring-up.md`](specs/14-bring-up.md) lists the checks a first session on a unit
makes, and [`specs/13-port-plan.md`](specs/13-port-plan.md) the build order.

## Layout

| Path | What |
|---|---|
| `specs/` | the specifications |

## License

MIT, see [`LICENSE`](LICENSE).
