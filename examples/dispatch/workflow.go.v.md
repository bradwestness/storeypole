# dispatch/workflow

Track the delivery attempts of one queued job. A job can wait for a retry or end in delivery or abandonment.

## Behavior

### `Step(state: State, event: Event) -> (State, error)`

- Returns `(err != nil) implies result == state`
- When `event is Start and (state is Queued or state is Waiting)`, returns `err == nil and result is Running`
- When `event is Retry and state is Running`, returns `err == nil and result is Waiting`
- When `event is Deliver and state is Running`, returns `err == nil and result is Delivered`
- When `event is Abandon and (state is Queued or state is Running or state is Waiting)`, returns `err == nil and result is Abandoned`

| state | event | returns | error |
| --- | --- | --- | --- |
| Queued | Start | Running | nil |
| Running | Retry | Waiting | nil |
| Waiting | Start | Running | nil |
| Running | Deliver | Delivered | nil |
| Waiting | Abandon | Abandoned | nil |
| Queued | Deliver | Queued | non_nil |
| Delivered | Retry | Delivered | non_nil |
| Abandoned | Start | Abandoned | non_nil |

#### State Machine
- Terminal check: `Terminal`

~~~mermaid
stateDiagram-v2
[*] --> Queued
Queued --> Running : Start
Queued --> Abandoned : Abandon
Running --> Waiting : Retry
Running --> Delivered : Deliver
Running --> Abandoned : Abandon
Waiting --> Running : Start
Waiting --> Abandoned : Abandon
Delivered --> [*]
Abandoned --> [*]
~~~

### `Terminal(state: State) -> bool`

- Returns `result == (state is Delivered or state is Abandoned)`

| state | returns |
| --- | --- |
| Waiting | false |
| Delivered | true |
| Abandoned | true |
