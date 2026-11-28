package clustering

import (
	"math"
	"math/rand"
)

// SphericalKMeans groups unit-normalized vectors into k clusters using
// spherical k-means with k-means++ seeding. It copies every input vector, so
// callers keep their slices untouched. Zero vectors stay zero, and centroids
// whose assigned vectors sum to zero keep their previous value instead of
// producing NaNs.
func SphericalKMeans(vectors [][]float32, k int, maxIter int, seed int64) (assignments []int, centroids [][]float32) {
	n := len(vectors)
	if n == 0 {
		return nil, nil
	}
	if maxIter <= 0 {
		maxIter = 25
	}
	if k <= 0 {
		return nil, nil
	}
	if k > n {
		k = n
	}

	unit := make([][]float32, n)
	for i, vec := range vectors {
		unit[i] = topicUnitVector(vec)
	}

	rng := rand.New(rand.NewSource(seed))
	centroids = make([][]float32, 0, k)
	centroids = append(centroids, topicCopyVector(unit[rng.Intn(n)]))
	for len(centroids) < k {
		weights := make([]float64, n)
		var total float64
		for i := range unit {
			maxSim := topicDot(unit[i], centroids[0])
			for _, centroid := range centroids[1:] {
				if sim := topicDot(unit[i], centroid); sim > maxSim {
					maxSim = sim
				}
			}
			weight := 1 - maxSim
			if weight < 0 {
				weight = 0
			}
			weights[i] = weight
			total += weight
		}
		next := n - 1
		if total > 0 {
			target := rng.Float64() * total
			var cumulative float64
			for i, weight := range weights {
				cumulative += weight
				if target < cumulative {
					next = i
					break
				}
			}
		} else {
			next = rng.Intn(n)
		}
		centroids = append(centroids, topicCopyVector(unit[next]))
	}

	assignments = make([]int, n)
	for i := range assignments {
		assignments[i] = -1
	}
	for iter := 0; iter < maxIter; iter++ {
		changed := false
		for i, vec := range unit {
			best := 0
			bestSim := topicDot(vec, centroids[0])
			for c := 1; c < len(centroids); c++ {
				if sim := topicDot(vec, centroids[c]); sim > bestSim {
					bestSim = sim
					best = c
				}
			}
			if assignments[i] != best {
				assignments[i] = best
				changed = true
			}
		}

		dims := len(unit[0])
		sums := make([][]float64, k)
		counts := make([]int, k)
		for c := 0; c < k; c++ {
			sums[c] = make([]float64, dims)
		}
		for i, vec := range unit {
			cluster := assignments[i]
			if cluster < 0 || cluster >= k {
				continue
			}
			counts[cluster]++
			for d, x := range vec {
				if d < dims {
					sums[cluster][d] += float64(x)
				}
			}
		}
		for c := 0; c < k; c++ {
			if counts[c] == 0 {
				continue
			}
			mean := make([]float32, dims)
			for d := range mean {
				mean[d] = float32(sums[c][d] / float64(counts[c]))
			}
			if topicNorm(mean) == 0 {
				continue
			}
			topicNormalize(mean)
			centroids[c] = mean
		}

		if !changed {
			break
		}
	}
	return assignments, centroids
}

// topicUnitVector returns a normalized copy of vec. Zero vectors stay zero.
func topicUnitVector(vec []float32) []float32 {
	out := make([]float32, len(vec))
	norm := topicNorm(vec)
	if norm == 0 {
		return out
	}
	for i, x := range vec {
		out[i] = float32(float64(x) / norm)
	}
	return out
}

func topicCopyVector(vec []float32) []float32 {
	out := make([]float32, len(vec))
	copy(out, vec)
	return out
}

// topicNormalize scales vec to unit length in place. Zero vectors are left
// alone so they never turn into NaNs.
func topicNormalize(vec []float32) {
	norm := topicNorm(vec)
	if norm == 0 {
		return
	}
	for i := range vec {
		vec[i] = float32(float64(vec[i]) / norm)
	}
}

func topicNorm(vec []float32) float64 {
	var sum float64
	for _, x := range vec {
		sum += float64(x) * float64(x)
	}
	return math.Sqrt(sum)
}

// topicDot treats a missing tail as zeros, so mixed-dimension inputs do not
// panic.
func topicDot(a, b []float32) float64 {
	n := len(a)
	if len(b) < n {
		n = len(b)
	}
	var sum float64
	for i := 0; i < n; i++ {
		sum += float64(a[i]) * float64(b[i])
	}
	return sum
}

// topicCosine returns the cosine similarity of a and b, or zero when either
// vector has no magnitude.
func topicCosine(a, b []float32) float64 {
	aNorm := topicNorm(a)
	bNorm := topicNorm(b)
	if aNorm == 0 || bNorm == 0 {
		return 0
	}
	return topicDot(a, b) / (aNorm * bNorm)
}

func topicClampInt(value, low, high int) int {
	if value < low {
		return low
	}
	if value > high {
		return high
	}
	return value
}
