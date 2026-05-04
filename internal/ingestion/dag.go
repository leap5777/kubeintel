package ingestion

import (
	"context"
	"log"
	"sync"
)

type DAG struct {
	Nodes map[string]*Node
}

func (d *DAG) Execute(ctx context.Context) {
	completed := make(map[string]bool)
	var mu sync.Mutex

	for len(completed) < len(d.Nodes) {

		var ready []*Node

		// find executable nodes
		for name, node := range d.Nodes {
			if completed[name] {
				continue
			}

			if dependenciesMet(node, completed) {
				ready = append(ready, node)
			}
		}

		if len(ready) == 0 {
			log.Println("❌ Deadlock detected in DAG")
			for name := range d.Nodes {
				if !completed[name] {
					log.Println("Pending node:", name)
				}
			}
			return
		}

		var wg sync.WaitGroup

		for _, node := range ready {
			wg.Add(1)

			go func(n *Node) {
				defer wg.Done()

				log.Println("▶ Running:", n.Name)

				if err := n.Run(ctx); err != nil {
					log.Printf("❌ Node failed: %s, err: %v\n", n.Name, err)
					return
				}

				mu.Lock()
				completed[n.Name] = true
				mu.Unlock()

				log.Println("✅ Completed:", n.Name)
			}(node)
		}

		wg.Wait()
	}
}

func dependenciesMet(node *Node, completed map[string]bool) bool {
	for _, dep := range node.Dependencies {
		if !completed[dep] {
			return false
		}
	}
	return true
}
