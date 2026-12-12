package simulate

import (
	"fmt"
	"math"

	"github.com/lawRathod/queuesim/godes/core/dists"
	"github.com/lawRathod/queuesim/model"
	"github.com/lawRathod/queuesim/spec"
)

// sampler returns a service or renewal distribution in simulated
// milliseconds. The godes distributions that take a Source are used directly;
// exponential and hyperexponential samplers live here because the exponential
// constructor in godes/core/dists owns its own seed instead of drawing from a
// simulation substream.
func sampler(d *spec.RDist, scale float64, src dists.Source) (model.ServiceDist, error) {
	mean := d.Mean * scale
	if !(mean > 0) || math.IsNaN(mean) || math.IsInf(mean, 0) {
		return nil, fmt.Errorf("distribution mean %v is not finite and > 0", d.Mean)
	}
	switch d.Kind {
	case spec.Exp:
		return expSampler{rate: 1 / mean, src: src}, nil
	case spec.Det:
		return dists.NewDeterministic(mean), nil
	case spec.Erlang:
		return dists.NewErlang(d.K, float64(d.K)/mean, src), nil
	case spec.Uniform:
		return dists.NewUniform(d.Min*scale, d.Max*scale, src), nil
	case spec.Lognormal:
		sigma2 := math.Log1p(d.SCV)
		sigma := math.Sqrt(sigma2)
		mu := math.Log(mean) - sigma2/2
		return dists.NewLognormal(mu, sigma, src), nil
	case spec.HyperExp:
		// Balanced-means two-phase fit: phase 1 carries probability p1 and
		// rate 2*p1/mean, phase 2 the rest.
		p1 := (1 + math.Sqrt((d.SCV-1)/(d.SCV+1))) / 2
		return hyperExpSampler{
			p1:    p1,
			rate1: 2 * p1 / mean,
			rate2: 2 * (1 - p1) / mean,
			src:   src,
		}, nil
	default:
		return nil, fmt.Errorf("unknown distribution %q", d.Kind)
	}
}

// expSampler draws an exponential time with the given rate per simulated
// millisecond from a named substream.
type expSampler struct {
	rate float64
	src  dists.Source
}

func (e expSampler) Sample() float64 { return expDraw(e.src, e.rate) }

// hyperExpSampler draws the balanced-means two-phase hyperexponential fit.
type hyperExpSampler struct {
	p1, rate1, rate2 float64
	src              dists.Source
}

func (h hyperExpSampler) Sample() float64 {
	if h.src.Float64() < h.p1 {
		return expDraw(h.src, h.rate1)
	}
	return expDraw(h.src, h.rate2)
}

// expDraw returns -ln(1-u)/rate, clamping the uniform draw away from the
// endpoints that would make the sample infinite.
func expDraw(src dists.Source, rate float64) float64 {
	u := src.Float64()
	if u <= 0 {
		u = 1e-12
	} else if u >= 1 {
		u = 1 - 1e-12
	}
	return -math.Log1p(-u) / rate
}
