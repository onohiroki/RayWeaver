package seed

// Direction numbers for the Sobol sequence, dimensions 2..66. Dimension 1 is
// the trivial van der Corput sequence and is generated in sobol.go, so the
// table below starts at dimension 2.
//
// Source: F. Y. Kuo and S. Joe, "Constructing Sobol sequences with better
// two-dimensional projections", SIAM J. Sci. Comput. 30(5), 2635-2654 (2008),
// table new-joe-kuo-6.21201.
//
// The authors' terms for incorporating the table:
//
//	You may incorporate this source code into your own program provided that
//	you
//	1) acknowledge the copyright owner in your program and publication
//	2) notify the copyright owner by email
//	3) offer feedback regarding your experience with different direction
//	   numbers
//
// The authors distribute the table under the following BSD-style notice:
//
//	Copyright (c) 2008, Frances Y. Kuo and Stephen Joe
//	All rights reserved.
//
//	Redistribution and use in source and binary forms, with or without
//	modification, are permitted provided that the following conditions are
//	met:
//
//	    Redistributions of source code must retain the above copyright
//	    notice, this list of conditions and the following disclaimer.
//
//	    Redistributions in binary form must reproduce the above copyright
//	    notice, this list of conditions and the following disclaimer in the
//	    documentation and/or other materials provided with the distribution.
//
//	    Neither the names of the copyright holders, the University of New
//	    South Wales, the University of Waikato, nor the names of its
//	    contributors may be used to endorse or promote products derived from
//	    this software without specific prior written permission.
//
//	THIS SOFTWARE IS PROVIDED BY THE COPYRIGHT HOLDERS AND CONTRIBUTORS "AS
//	IS" AND ANY EXPRESS OR IMPLIED WARRANTIES, INCLUDING, BUT NOT LIMITED TO,
//	THE IMPLIED WARRANTIES OF MERCHANTABILITY AND FITNESS FOR A PARTICULAR
//	PURPOSE ARE DISCLAIMED. IN NO EVENT SHALL THE COPYRIGHT HOLDER OR
//	CONTRIBUTORS BE LIABLE FOR ANY DIRECT, INDIRECT, INCIDENTAL, SPECIAL,
//	EXEMPLARY, OR CONSEQUENTIAL DAMAGES (INCLUDING, BUT NOT LIMITED TO,
//	PROCUREMENT OF SUBSTITUTE GOODS OR SERVICES; LOSS OF USE, DATA, OR
//	PROFITS; OR BUSINESS INTERRUPTION) HOWEVER CAUSED AND ON ANY THEORY OF
//	LIABILITY, WHETHER IN CONTRACT, STRICT LIABILITY, OR TORT (INCLUDING
//	NEGLIGENCE OR OTHERWISE) ARISING IN ANY WAY OUT OF THE USE OF THIS
//	SOFTWARE, EVEN IF ADVISED OF THE POSSIBILITY OF SUCH DAMAGE.

// sobolParam is one row of the direction-number table: the degree s of the
// primitive polynomial, its interior coefficients a (bit s-1-i is a_i), and the
// initial direction integers m_1..m_s.
type sobolParam struct {
	s int
	a uint32
	m []uint32
}

// sobolParams[0] describes dimension 2; adding one gives the dimension index.
var sobolParams = []sobolParam{
	{s: 1, a: 0, m: []uint32{1}},
	{s: 2, a: 1, m: []uint32{1, 3}},
	{s: 3, a: 1, m: []uint32{1, 3, 1}},
	{s: 3, a: 2, m: []uint32{1, 1, 1}},
	{s: 4, a: 1, m: []uint32{1, 1, 3, 3}},
	{s: 4, a: 4, m: []uint32{1, 3, 5, 13}},
	{s: 5, a: 2, m: []uint32{1, 1, 5, 5, 17}},
	{s: 5, a: 4, m: []uint32{1, 1, 5, 5, 5}},
	{s: 5, a: 7, m: []uint32{1, 1, 7, 11, 19}},
	{s: 5, a: 11, m: []uint32{1, 1, 5, 1, 1}},
	{s: 5, a: 13, m: []uint32{1, 1, 1, 3, 11}},
	{s: 5, a: 14, m: []uint32{1, 3, 5, 5, 31}},
	{s: 6, a: 1, m: []uint32{1, 3, 3, 9, 7, 49}},
	{s: 6, a: 13, m: []uint32{1, 1, 1, 15, 21, 21}},
	{s: 6, a: 16, m: []uint32{1, 3, 1, 13, 27, 49}},
	{s: 6, a: 19, m: []uint32{1, 1, 1, 15, 7, 5}},
	{s: 6, a: 22, m: []uint32{1, 3, 1, 15, 13, 25}},
	{s: 6, a: 25, m: []uint32{1, 1, 5, 5, 19, 61}},
	{s: 7, a: 1, m: []uint32{1, 3, 7, 11, 23, 15, 103}},
	{s: 7, a: 4, m: []uint32{1, 3, 7, 13, 13, 15, 69}},
	{s: 7, a: 7, m: []uint32{1, 1, 3, 13, 7, 35, 63}},
	{s: 7, a: 8, m: []uint32{1, 3, 5, 9, 1, 25, 53}},
	{s: 7, a: 14, m: []uint32{1, 3, 1, 13, 9, 35, 107}},
	{s: 7, a: 19, m: []uint32{1, 3, 1, 5, 27, 61, 31}},
	{s: 7, a: 21, m: []uint32{1, 1, 5, 11, 19, 41, 61}},
	{s: 7, a: 28, m: []uint32{1, 3, 5, 3, 3, 13, 69}},
	{s: 7, a: 31, m: []uint32{1, 1, 7, 13, 1, 19, 1}},
	{s: 7, a: 32, m: []uint32{1, 3, 7, 5, 13, 19, 59}},
	{s: 7, a: 37, m: []uint32{1, 1, 3, 9, 25, 29, 41}},
	{s: 7, a: 41, m: []uint32{1, 3, 5, 13, 23, 1, 55}},
	{s: 7, a: 42, m: []uint32{1, 3, 7, 3, 13, 59, 17}},
	{s: 7, a: 50, m: []uint32{1, 3, 1, 3, 5, 53, 69}},
	{s: 7, a: 55, m: []uint32{1, 1, 5, 5, 23, 33, 13}},
	{s: 7, a: 56, m: []uint32{1, 1, 7, 7, 1, 61, 123}},
	{s: 7, a: 59, m: []uint32{1, 1, 7, 9, 13, 61, 49}},
	{s: 7, a: 62, m: []uint32{1, 3, 3, 5, 3, 55, 33}},
	{s: 8, a: 14, m: []uint32{1, 3, 1, 15, 31, 13, 49, 245}},
	{s: 8, a: 21, m: []uint32{1, 3, 5, 15, 31, 59, 63, 97}},
	{s: 8, a: 22, m: []uint32{1, 3, 1, 11, 11, 11, 77, 249}},
	{s: 8, a: 38, m: []uint32{1, 3, 1, 11, 27, 43, 71, 9}},
	{s: 8, a: 47, m: []uint32{1, 1, 7, 15, 21, 11, 81, 45}},
	{s: 8, a: 49, m: []uint32{1, 3, 7, 3, 25, 31, 65, 79}},
	{s: 8, a: 50, m: []uint32{1, 3, 1, 1, 19, 11, 3, 205}},
	{s: 8, a: 52, m: []uint32{1, 1, 5, 9, 19, 21, 29, 157}},
	{s: 8, a: 56, m: []uint32{1, 3, 7, 11, 1, 33, 89, 185}},
	{s: 8, a: 67, m: []uint32{1, 3, 3, 3, 15, 9, 79, 71}},
	{s: 8, a: 70, m: []uint32{1, 3, 7, 11, 15, 39, 119, 27}},
	{s: 8, a: 84, m: []uint32{1, 1, 3, 1, 11, 31, 97, 225}},
	{s: 8, a: 97, m: []uint32{1, 1, 1, 3, 23, 43, 57, 177}},
	{s: 8, a: 103, m: []uint32{1, 3, 7, 7, 17, 17, 37, 71}},
	{s: 8, a: 115, m: []uint32{1, 3, 1, 5, 27, 63, 123, 213}},
	{s: 8, a: 122, m: []uint32{1, 1, 3, 5, 11, 43, 53, 133}},
	{s: 9, a: 8, m: []uint32{1, 3, 5, 5, 29, 17, 47, 173, 479}},
	{s: 9, a: 13, m: []uint32{1, 3, 3, 11, 3, 1, 109, 9, 69}},
	{s: 9, a: 16, m: []uint32{1, 1, 1, 5, 17, 39, 23, 5, 343}},
	{s: 9, a: 22, m: []uint32{1, 3, 1, 5, 25, 15, 31, 103, 499}},
	{s: 9, a: 25, m: []uint32{1, 1, 1, 11, 11, 17, 63, 105, 183}},
	{s: 9, a: 44, m: []uint32{1, 1, 5, 11, 9, 29, 97, 231, 363}},
	{s: 9, a: 47, m: []uint32{1, 1, 5, 15, 19, 45, 41, 7, 383}},
	{s: 9, a: 52, m: []uint32{1, 3, 7, 7, 31, 19, 83, 137, 221}},
	{s: 9, a: 55, m: []uint32{1, 1, 1, 3, 23, 15, 111, 223, 83}},
	{s: 9, a: 59, m: []uint32{1, 1, 5, 13, 31, 15, 55, 25, 161}},
	{s: 9, a: 62, m: []uint32{1, 1, 3, 13, 25, 47, 39, 87, 257}},
	{s: 9, a: 67, m: []uint32{1, 1, 1, 11, 21, 53, 125, 249, 293}},
	{s: 9, a: 74, m: []uint32{1, 1, 7, 11, 11, 7, 57, 79, 323}},
}
