package main

// signals.go: Ctrl+C, SIGTERM y SIGHUP.
//
// Con la acción por defecto, un Ctrl+C a mitad de start o de save deja el lock
// de los comentarios tomado o la rama de review a medio abrir. Acá la señal
// espera a que termine el proceso de git en curso y se atiende en el próximo
// checkpoint:
//
//   - sin nada registrado, el proceso termina en el acto;
//   - con armUndo, primero se deshace lo registrado, del último al primero;
//   - dentro de shield, la operación ya pasó su punto de no retorno y los
//     pasos que le quedan son cortos: se completan.
//
// En Windows sólo llegan Ctrl+C y el cierre de la consola: TerminateProcess no
// se puede atender, y para eso están los journals.

import (
	"os"
	"os/signal"
	"sync"
	"syscall"
)

var signals struct {
	sync.Mutex
	code   int     // 128 + señal; 0 si no llegó ninguna
	undo   []*undo // como una pila de traps
	shield int     // deshaciendo o pasado el punto de no retorno
}

// undo es lo que hay que deshacer si la operación no llega a terminar.
type undo struct {
	f    func()
	done bool
}

func watchSignals() {
	ch := make(chan os.Signal, 4)
	signal.Notify(ch, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	go func() {
		for sig := range ch {
			signals.Lock()
			if signals.code == 0 {
				signals.code = 130
				if n, ok := sig.(syscall.Signal); ok {
					signals.code = 128 + int(n)
				}
			}
			if len(signals.undo) == 0 && signals.shield == 0 {
				os.Exit(signals.code)
			}
			signals.Unlock()
		}
	}()
}

// armUndo registra f junto a la escritura que deshace. Después de terminar,
// disarm; si la operación falla, run. f corre una sola vez y puede usar git.
func armUndo(f func()) *undo {
	signals.Lock()
	defer signals.Unlock()
	u := &undo{f: f}
	signals.undo = append(signals.undo, u)
	return u
}

// scratch borra los temporales al terminar, también si llega una señal:
// defer scratch(tmp).run()
func scratch(paths ...string) *undo {
	return armUndo(func() {
		for _, path := range paths {
			removeTree(path)
		}
	})
}

// scratchTemp crea un temporal ya registrado: una señal no puede caer entre
// las dos cosas. suffixes son los archivos que git deja al lado, como .lock.
func scratchTemp(create func() (string, error), suffixes ...string) (string, *undo, error) {
	defer shield()()
	path, err := create()
	if err != nil {
		return "", nil, err
	}
	paths := []string{path}
	for _, suffix := range suffixes {
		paths = append(paths, path+suffix)
	}
	return path, scratch(paths...), nil
}

// scratchIndex es una copia temporal del índice, al lado del vivo.
func scratchIndex(index string) (string, *undo, error) {
	return scratchTemp(func() (string, error) { return createTemp(index + ".review") }, ".lock")
}

// disarm da por terminada la operación: una señal posterior no la deshace.
func (u *undo) disarm() {
	if u == nil {
		return
	}
	signals.Lock()
	defer signals.Unlock()
	u.drop()
}

// run deshace por un error de la operación, si no se deshizo ya.
func (u *undo) run() {
	if u == nil {
		return
	}
	signals.Lock()
	if u.done {
		signals.Unlock()
		return
	}
	u.drop()
	signals.shield++ // en el mismo paso: entre los dos, una señal no desharía nada
	signals.Unlock()
	u.f()
	unshield()
}

// drop se llama con el mutex tomado.
func (u *undo) drop() {
	u.done = true
	for i, other := range signals.undo {
		if other == u {
			signals.undo = append(signals.undo[:i:i], signals.undo[i+1:]...)
			return
		}
	}
}

// shield completa lo que sigue aunque llegue una señal, que se atiende recién
// en release. Quien termina el proceso sin llamarlo la ignora: llegó tarde.
func shield() (release func()) {
	checkpoint()
	signals.Lock()
	signals.shield++
	signals.Unlock()
	return unshield
}

func unshield() {
	signals.Lock()
	signals.shield--
	signals.Unlock()
	checkpoint()
}

// shielded: los hijos que se lanzan ahora no deben recibir el Ctrl+C de la
// terminal, que le llega a todo el grupo de procesos.
func shielded() bool {
	signals.Lock()
	defer signals.Unlock()
	return signals.shield > 0
}

// checkpoint es un punto seguro entre dos pasos. Lo llaman gitCmd y cada
// escritura propia.
func checkpoint() {
	signals.Lock()
	if signals.code == 0 || signals.shield > 0 {
		signals.Unlock()
		return
	}
	signals.shield++
	pending, code := signals.undo, signals.code
	signals.undo = nil
	for _, u := range pending {
		u.done = true
	}
	signals.Unlock()
	for i := len(pending) - 1; i >= 0; i-- {
		pending[i].f()
	}
	os.Exit(code)
}
