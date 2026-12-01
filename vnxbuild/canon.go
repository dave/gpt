package vnxbuild

import (
	"context"
	"fmt"
	"slices"

	"github.com/dave/vnx/go/pkg/merge"
)

// walkStep is one arc of a walk the builder keeps, and the way it is walked.
type walkStep struct {
	arc     merge.ArcID
	forward bool
}

// walkCanon is a merge.Canon over a MemCanon that keeps the builder's walks
// on live arcs. A later leg may cut an arc an earlier walk runs over
// (SplitArc deletes the parent): walkCanon puts the two halves in its place
// in every walk, in the walk's direction, as the app's split writer carries
// the highlight paths over to the halves (network.StoreSplitTx).
type walkCanon struct {
	*merge.MemCanon
	walks  map[int][]walkStep // by walk id
	splits int                // arcs cut, by any leg or the cross-section pass
}

func newWalkCanon() (*walkCanon, error) {
	mc, err := merge.NewMemCanon(merge.MemCanonSnapshot{})
	if err != nil {
		return nil, err
	}
	return &walkCanon{MemCanon: mc, walks: map[int][]walkStep{}}, nil
}

var _ merge.Canon = (*walkCanon)(nil)

// SplitArc cuts the arc and remaps every walk over it.
func (c *walkCanon) SplitArc(ctx context.Context, id merge.ArcID, s merge.PolylineSplit) (merge.SplitIDs, error) {
	ids, err := c.MemCanon.SplitArc(ctx, id, s)
	if err != nil {
		return ids, err
	}
	c.splits++
	for k, w := range c.walks {
		if !slices.ContainsFunc(w, func(st walkStep) bool { return st.arc == id }) {
			continue
		}
		var out []walkStep
		for _, st := range w {
			switch {
			case st.arc != id:
				out = append(out, st)
			case st.forward:
				out = append(out, walkStep{ids.Prior, true}, walkStep{ids.Next, true})
			default:
				out = append(out, walkStep{ids.Next, false}, walkStep{ids.Prior, false})
			}
		}
		c.walks[k] = out
	}
	return ids, nil
}

// keep records a leg's walk under id, from AddLeg's pieces.
func (c *walkCanon) keep(id int, pieces []merge.LegArcRef) error {
	if _, ok := c.walks[id]; ok {
		return fmt.Errorf("walk %d is kept twice", id)
	}
	if len(pieces) == 0 {
		return fmt.Errorf("walk %d: the leg walks no arc", id)
	}
	w := make([]walkStep, len(pieces))
	for i, p := range pieces {
		switch p.Direction {
		case merge.DirForward:
			w[i] = walkStep{p.Arc.ID, true}
		case merge.DirReverse:
			w[i] = walkStep{p.Arc.ID, false}
		default:
			return fmt.Errorf("walk %d: piece %d has direction %d", id, i, p.Direction)
		}
	}
	c.walks[id] = w
	return nil
}

// walkNodes is walk id's nodes: nodes[i] is where arc i is entered, the last
// where the walk ends. It fails on an arc the canon no longer has, or on two
// arcs in a row that do not meet.
func (c *walkCanon) walkNodes(ctx context.Context, id int) ([]merge.NodeID, error) {
	w, ok := c.walks[id]
	if !ok {
		return nil, fmt.Errorf("walk %d is not kept", id)
	}
	var nodes []merge.NodeID
	for i, st := range w {
		if _, live, err := c.CanonArc(ctx, st.arc); err != nil {
			return nil, err
		} else if !live {
			return nil, fmt.Errorf("walk %d: arc %d is gone", id, st.arc)
		}
		a, z, err := c.ArcEnds(ctx, st.arc)
		if err != nil {
			return nil, err
		}
		if !st.forward {
			a, z = z, a
		}
		if i == 0 {
			nodes = append(nodes, a)
		} else if nodes[len(nodes)-1] != a {
			return nil, fmt.Errorf("walk %d: arc %d enters at node %d, but the walk is at node %d", id, st.arc, a, nodes[len(nodes)-1])
		}
		nodes = append(nodes, z)
	}
	return nodes, nil
}
